package config_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/15SOAT-JVGG/oficina-lambda-auth/internal/config"
)

const pemText = "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n"

func env(values map[string]string) config.Lookup {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func completeEnv() map[string]string {
	return map[string]string{
		"OS_BASE_URL":         "http://os.internal",
		"JWT_PRIVATE_KEY_B64": base64.StdEncoding.EncodeToString([]byte(pemText)),
	}
}

func TestFromEnv(t *testing.T) {
	t.Run("aplica os defaults", func(t *testing.T) {
		cfg, err := config.FromEnv(env(completeEnv()))
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if cfg.OSBaseURL != "http://os.internal" || cfg.JWTIssuer != "oficina-api" {
			t.Errorf("defaults inesperados: %+v", cfg)
		}
		if cfg.TokenLifetime != 60*time.Minute {
			t.Errorf("TokenLifetime = %v, esperado 60m", cfg.TokenLifetime)
		}
		if cfg.JWTPrivateKeyPEM != pemText {
			t.Errorf("a chave deveria ser decodificada de base64, veio %q", cfg.JWTPrivateKeyPEM)
		}
	})

	t.Run("respeita os valores informados", func(t *testing.T) {
		values := completeEnv()
		values["JWT_ISSUER"] = "outro"
		values["JWT_EXPIRATION_MINUTES"] = "15"

		cfg, err := config.FromEnv(env(values))
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if cfg.JWTIssuer != "outro" || cfg.TokenLifetime != 15*time.Minute {
			t.Errorf("valores ignorados: %+v", cfg)
		}
	})

	t.Run("lista todas as variáveis obrigatórias ausentes", func(t *testing.T) {
		_, err := config.FromEnv(env(map[string]string{}))
		if err == nil {
			t.Fatal("esperado erro")
		}
		for _, name := range []string{"OS_BASE_URL", "JWT_PRIVATE_KEY_B64"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("o erro deveria citar %s: %v", name, err)
			}
		}
	})

	t.Run("trata valor em branco como ausente", func(t *testing.T) {
		values := completeEnv()
		values["OS_BASE_URL"] = "   "

		if _, err := config.FromEnv(env(values)); err == nil || !strings.Contains(err.Error(), "OS_BASE_URL") {
			t.Errorf("esperado erro citando OS_BASE_URL: %v", err)
		}
	})

	t.Run("recusa chave que não é base64", func(t *testing.T) {
		values := completeEnv()
		values["JWT_PRIVATE_KEY_B64"] = "%%%"

		if _, err := config.FromEnv(env(values)); err == nil || !strings.Contains(err.Error(), "base64") {
			t.Errorf("esperado erro de base64: %v", err)
		}
	})

	t.Run("recusa validade que não é inteiro positivo", func(t *testing.T) {
		for _, invalid := range []string{"abc", "0", "-5"} {
			values := completeEnv()
			values["JWT_EXPIRATION_MINUTES"] = invalid

			if _, err := config.FromEnv(env(values)); err == nil {
				t.Errorf("JWT_EXPIRATION_MINUTES=%q deveria ser recusado", invalid)
			}
		}
	})

	t.Run("recusa validade que estoura time.Duration", func(t *testing.T) {
		values := completeEnv()
		values["JWT_EXPIRATION_MINUTES"] = "1000000000000000"

		if _, err := config.FromEnv(env(values)); err == nil || !strings.Contains(err.Error(), "JWT_EXPIRATION_MINUTES") {
			t.Errorf("esperado erro citando JWT_EXPIRATION_MINUTES: %v", err)
		}
	})

	t.Run("recusa endereço do OS que não é URL http", func(t *testing.T) {
		for _, invalid := range []string{"os.internal", "ftp://os.internal", "http://"} {
			values := completeEnv()
			values["OS_BASE_URL"] = invalid

			if _, err := config.FromEnv(env(values)); err == nil || !strings.Contains(err.Error(), "OS_BASE_URL") {
				t.Errorf("OS_BASE_URL=%q deveria ser recusado: %v", invalid, err)
			}
		}
	})

	t.Run("normaliza espaços nas demais variáveis", func(t *testing.T) {
		values := completeEnv()
		values["OS_BASE_URL"] = " http://os.internal \n"
		values["JWT_PRIVATE_KEY_B64"] = " " + values["JWT_PRIVATE_KEY_B64"] + "\n"

		cfg, err := config.FromEnv(env(values))
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if cfg.OSBaseURL != "http://os.internal" || cfg.JWTPrivateKeyPEM != pemText {
			t.Errorf("valores não normalizados: %+v", cfg)
		}
	})
}
