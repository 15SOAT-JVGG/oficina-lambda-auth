package osapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/cpf"
	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/osapi"
)

const customerID = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

type tokenSource struct{ err error }

func (s tokenSource) IssueService() (string, error) { return "service-token", s.err }

func document(t *testing.T) cpf.CPF {
	t.Helper()
	parsed, err := cpf.Parse("529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func server(t *testing.T, status int, body string) string {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://127.0.0.1:1/")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(fake.Close)
	return fake.URL
}

func TestFindByCPFSendsPrivateContract(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.String() != "/internal/customers/lookup" {
			t.Errorf("requisição inesperada: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer service-token" || string(body) != `{"document":"52998224725"}` {
			t.Errorf("contrato inesperado: %q %s", r.Header.Get("Authorization"), body)
		}
		_, _ = io.WriteString(w, `{"customerId":"`+customerID+`","active":true}`)
	}))
	defer fake.Close()

	customer, err := osapi.NewCustomers(fake.URL+"/", tokenSource{}).FindByCPF(context.Background(), document(t))

	if err != nil || customer == nil || customer.ID.String() != customerID || !customer.Active {
		t.Fatalf("customer = %+v, err = %v", customer, err)
	}
}

func TestFindByCPFResults(t *testing.T) {
	tests := map[string]struct {
		status  int
		body    string
		found   bool
		wantErr bool
	}{
		"cliente inativo":         {200, `{"customerId":"` + customerID + `","active":false}`, true, false},
		"CPF sem cadastro":        {404, `{"code":"CUSTOMER_NOT_FOUND"}`, false, false},
		"404 de rota inexistente": {404, `<html>`, false, true},
		"token recusado":          {403, ``, false, true},
		"OS indisponível":         {503, ``, false, true},
		"redirecionamento":        {307, ``, false, true},
		"corpo ilegível":          {200, `{`, false, true},
		"resposta sem active":     {200, `{"customerId":"` + customerID + `"}`, false, true},
		"resposta sem o id":       {200, `{"active":true}`, false, true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			customers := osapi.NewCustomers(server(t, test.status, test.body), tokenSource{})

			customer, err := customers.FindByCPF(context.Background(), document(t))

			if (customer != nil) != test.found || (err != nil) != test.wantErr {
				t.Fatalf("customer = %+v, err = %v", customer, err)
			}
			if customer != nil && customer.Active {
				t.Error("o cliente deveria estar inativo")
			}
			if err != nil && strings.Contains(err.Error(), "52998224725") {
				t.Errorf("o erro expõe o CPF: %v", err)
			}
		})
	}
}

func TestFindByCPFStopsOnTimeout(t *testing.T) {
	release := make(chan struct{})
	fake := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer fake.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := osapi.NewCustomers(fake.URL, tokenSource{}).FindByCPF(ctx, document(t))

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, esperado prazo esgotado", err)
	}
}

func TestFindByCPFFailsWithoutServiceToken(t *testing.T) {
	want := errors.New("sem chave")
	if _, err := osapi.NewCustomers("http://127.0.0.1:1", tokenSource{want}).FindByCPF(context.Background(), document(t)); !errors.Is(err, want) {
		t.Fatalf("err = %v", err)
	}
}
