// Package osapi consulta o cliente pelo contrato privado do OS Service, único dono desse dado.
package osapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"

	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/auth"
	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/cpf"
	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/telemetry"
)

const (
	lookupPath       = "/internal/customers/lookup"
	codeNotFound     = "CUSTOMER_NOT_FOUND"
	maxResponseBytes = 16 << 10
	// requestTimeout fica abaixo do timeout da função para a falha virar resposta 500, e não um corte da Lambda.
	requestTimeout = 5 * time.Second
)

// TokenSource assina o token que identifica a função perante o OS.
type TokenSource interface {
	IssueService() (string, error)
}

// Customers implementa auth.CustomerLookup sobre HTTP.
type Customers struct {
	url    string
	tokens TokenSource
	client *http.Client
}

// NewCustomers cria o adaptador. Keep-alive fica desligado porque a Lambda congela entre invocações e
// voltaria com conexões que o OS já fechou; dentro da VPC reabrir custa pouco.
func NewCustomers(baseURL string, tokens TokenSource) *Customers {
	return &Customers{
		url:    strings.TrimRight(baseURL, "/") + lookupPath,
		tokens: tokens,
		client: &http.Client{
			Timeout:   requestTimeout,
			Transport: &http.Transport{DisableKeepAlives: true},
			// O token não pode seguir para outro destino.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// FindByCPF devolve o cliente com aquele CPF, ou nil, nil quando não há cadastro.
func (c *Customers) FindByCPF(ctx context.Context, document cpf.CPF) (*auth.Customer, error) {
	ctx, span := telemetry.StartClient(ctx, "customer.lookup")
	defer span.End()

	customer, err := c.lookup(ctx, document)
	switch {
	case err != nil:
		telemetry.MarkError(span, "os.lookup_error")
	case customer == nil:
		span.SetAttributes(attribute.String("app.lookup.result", "not_found"))
	default:
		span.SetAttributes(attribute.String("app.lookup.result", "found"))
	}
	return customer, err
}

func (c *Customers) lookup(ctx context.Context, document cpf.CPF) (*auth.Customer, error) {
	serviceToken, err := c.tokens.IssueService()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]string{"document": document.Digits()})
	if err != nil {
		return nil, fmt.Errorf("montar consulta ao OS: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("montar consulta ao OS: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+serviceToken)
	telemetry.Inject(ctx, request.Header)

	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("consultar cliente no OS: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	payload := io.LimitReader(response.Body, maxResponseBytes)

	switch response.StatusCode {
	case http.StatusOK:
		return decodeCustomer(payload)
	case http.StatusNotFound:
		// Um 404 sem este código é rota ausente ou proxy, e não pode passar por "CPF sem cadastro".
		var failure struct {
			Code string `json:"code"`
		}
		if json.NewDecoder(payload).Decode(&failure) == nil && failure.Code == codeNotFound {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("consultar cliente no OS: HTTP %d", response.StatusCode)
}

func decodeCustomer(payload io.Reader) (*auth.Customer, error) {
	var found struct {
		CustomerID uuid.UUID `json:"customerId"`
		Active     *bool     `json:"active"`
	}
	if err := json.NewDecoder(payload).Decode(&found); err != nil {
		return nil, fmt.Errorf("ler resposta do OS: %w", err)
	}
	if found.CustomerID == uuid.Nil || found.Active == nil {
		return nil, errors.New("ler resposta do OS: faltam campos obrigatórios")
	}
	return &auth.Customer{ID: found.CustomerID, Active: *found.Active}, nil
}
