package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/contract"
	authdomain "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// hmacWithSecret firma header(HS256, kid).payload con HMAC-SHA256 y secret.
func hmacWithSecret(t *testing.T, payloadB64, secret, kid string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT","kid":"` + kid + `"}`))
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(header + "." + payloadB64))
	return header + "." + payloadB64 + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Spec 024, fase 4: las rutas protegidas con el emisor ES256 (con kid).

func es256Issuer(t *testing.T, mutate func(*security.KeyConfig)) (*security.JWT, security.GeneratedKey) {
	t.Helper()
	k, err := security.GenerateES256Key()
	if err != nil {
		t.Fatal(err)
	}
	cfg := security.KeyConfig{Alg: security.AlgES256, SigningKey: security.EncodeOneLine(k.PrivatePEM), SigningKID: k.KID}
	if mutate != nil {
		mutate(&cfg)
	}
	j, err := security.NewJWTWithKeys(cfg, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return j, k
}

func notFoundLookup(_ context.Context, _ string) (authdomain.User, error) {
	return authdomain.User{}, authdomain.ErrUserNotFound
}

// TestProtectedOperationsES256 verifica, en todas las operaciones protegidas,
// que con ES256 se rechazan: sin sesión, token HS256 (migración terminada),
// kid desconocido, alg none, confusión de algoritmo y firma alterada; y que un
// token válido de persona usuaria llega a RequireRole (403 en administración).
func TestProtectedOperationsES256(t *testing.T) {
	jwt, k := es256Issuer(t, nil)
	h, _ := securityRouterWithJWT(t, jwt, notFoundLookup)
	h = contract.Wrap(t, h, "")

	legacy, _ := security.NewJWT(testSecret, time.Minute)
	hsTok, _ := legacy.Issue("6731a2b3c4d5e6f7a8b9c0d1", "user")
	stranger, _ := es256Issuer(t, nil)
	unknownKID, _ := stranger.Issue("6731a2b3c4d5e6f7a8b9c0d1", "user")
	valid, err := jwt.Issue("6731a2b3c4d5e6f7a8b9c0d1", "user")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ".")
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"`+k.KID+`"}`)) + "." + parts[1] + "."
	// Confusión: el cuerpo legítimo firmado con HMAC usando la pública como secreto.
	confusion := hmacWithSecret(t, parts[1], string(k.PublicPEM), k.KID)

	attempts := map[string]string{
		"sin cabecera":       "",
		"HS256 retirado":     "Bearer " + hsTok,
		"kid desconocido":    "Bearer " + unknownKID,
		"alg none":           "Bearer " + none,
		"confusión de alg":   "Bearer " + confusion,
		"firma alterada":     "Bearer " + valid[:len(valid)-2] + "xx",
		"sin esquema Bearer": valid,
	}
	n := 0
	for _, op := range contractOperations(t) {
		if !op.protected {
			continue
		}
		n++
		for name, authz := range attempts {
			t.Run(op.key+"/"+name, func(t *testing.T) {
				assertError(t, do(h, op.method, concrete(op.path), authz), http.StatusUnauthorized, "unauthorized")
			})
		}
	}
	if n < 67 {
		t.Fatalf("solo %d operaciones protegidas", n)
	}
	admin := 0
	for _, op := range contractOperations(t) {
		if routeClasses[op.key] != classAdmin {
			continue
		}
		admin++
		t.Run("admin/"+op.key, func(t *testing.T) {
			assertError(t, do(h, op.method, concrete(op.path), "Bearer "+valid), http.StatusForbidden, "forbidden")
		})
	}
	if admin != 6 {
		t.Fatalf("operaciones de administración = %d", admin)
	}
}

// TestRotationKeepsSessionsOnRoutes: con la clave anterior en verify, el token
// emitido con ella sigue pasando por el router; el de una clave ajena no.
func TestRotationKeepsSessionsOnRoutes(t *testing.T) {
	oldJWT, oldKey := es256Issuer(t, nil)
	oldTok, _ := oldJWT.Issue("6731a2b3c4d5e6f7a8b9c0d1", "user")
	rotated, _ := es256Issuer(t, func(c *security.KeyConfig) {
		c.VerifyKeys = []security.VerifyKey{{KID: oldKey.KID, PublicPEM: security.EncodeOneLine(oldKey.PublicPEM)}}
	})
	h, _ := securityRouterWithJWT(t, rotated, notFoundLookup)
	h = contract.Wrap(t, h, "")
	for _, op := range contractOperations(t) {
		if routeClasses[op.key] != classAdmin {
			continue
		}
		// 403 y no 401: la autenticación aceptó el token firmado con la clave anterior.
		assertError(t, do(h, op.method, concrete(op.path), "Bearer "+oldTok), http.StatusForbidden, "forbidden")
		break
	}
	retired, _ := es256Issuer(t, nil)
	h2, _ := securityRouterWithJWT(t, retired, notFoundLookup)
	h2 = contract.Wrap(t, h2, "")
	for _, op := range contractOperations(t) {
		if routeClasses[op.key] == classAdmin {
			assertError(t, do(h2, op.method, concrete(op.path), "Bearer "+oldTok), http.StatusUnauthorized, "unauthorized")
			break
		}
	}
}
