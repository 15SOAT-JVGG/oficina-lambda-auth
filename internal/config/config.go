// Package config lê a configuração da função das variáveis de ambiente preenchidas pelo Terraform.
package config

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultIssuer            = "oficina-api"
	defaultExpirationMinutes = 60
	// maxExpirationMinutes é o maior valor que ainda cabe em time.Duration sem estourar.
	maxExpirationMinutes = int(math.MaxInt64 / int64(time.Minute))
)

// Config reúne tudo o que a função precisa para consultar o OS Service e assinar tokens.
type Config struct {
	OSBaseURL string

	JWTPrivateKeyPEM string
	JWTIssuer        string
	TokenLifetime    time.Duration
}

// Lookup resolve uma variável de ambiente; os.LookupEnv satisfaz a assinatura.
type Lookup func(key string) (string, bool)

// FromEnv lê e valida a configuração. A chave privada chega em base64 porque variável de ambiente
// não carrega quebra de linha de PEM com segurança.
func FromEnv(lookup Lookup) (Config, error) {
	// Valor só com espaços conta como ausente.
	get := func(key, fallback string) string {
		value, _ := lookup(key)
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
		return fallback
	}

	var problems []error
	required := func(key string) string {
		value := get(key, "")
		if value == "" {
			problems = append(problems, fmt.Errorf("variável %s é obrigatória", key))
		}
		return value
	}

	cfg := Config{
		OSBaseURL: required("OS_BASE_URL"),
		JWTIssuer: get("JWT_ISSUER", defaultIssuer),
	}
	if parsed, err := url.Parse(cfg.OSBaseURL); cfg.OSBaseURL != "" &&
		(err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https")) {
		problems = append(problems, errors.New("OS_BASE_URL precisa ser uma URL http ou https"))
	}

	privateKey, err := decodePrivateKey(required("JWT_PRIVATE_KEY_B64"))
	if err != nil {
		problems = append(problems, err)
	}
	cfg.JWTPrivateKeyPEM = privateKey

	minutes, err := strconv.Atoi(get("JWT_EXPIRATION_MINUTES", strconv.Itoa(defaultExpirationMinutes)))
	if err != nil || minutes <= 0 || minutes > maxExpirationMinutes {
		problems = append(problems, fmt.Errorf("JWT_EXPIRATION_MINUTES precisa ser um inteiro entre 1 e %d", maxExpirationMinutes))
	}
	cfg.TokenLifetime = time.Duration(minutes) * time.Minute

	if len(problems) > 0 {
		return Config{}, errors.Join(problems...)
	}
	return cfg, nil
}
