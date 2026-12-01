package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

func TestJWTKeygen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jwt.env")
	var out, errb bytes.Buffer
	if code := runJWTKeygen([]string{"--out", path}, &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errb.String())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
			t.Errorf("modo = %v, want 600", st.Mode().Perm())
		}
	}
	vars := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		k, v, _ := strings.Cut(line, "=")
		vars[k] = v
	}
	if vars["JWT_SIGNING_KEY"] == "" || vars["JWT_SIGNING_KID"] == "" {
		t.Fatalf("archivo = %d bytes sin las dos variables", len(raw))
	}
	// La privada nunca sale por stdout ni stderr; la pública sí.
	priv, _ := security.ParseECPrivateKey(vars["JWT_SIGNING_KEY"])
	if priv == nil {
		t.Fatal("la clave escrita no es una privada ES256 válida")
	}
	for _, s := range []string{out.String(), errb.String()} {
		if strings.Contains(s, vars["JWT_SIGNING_KEY"]) || strings.Contains(s, "PRIVATE KEY") {
			t.Error("la clave privada salió por la salida estándar")
		}
	}
	if !strings.Contains(out.String(), "PUBLIC KEY") || !strings.Contains(out.String(), vars["JWT_SIGNING_KID"]) {
		t.Errorf("stdout sin la parte pública: %q", out.String())
	}
	// El archivo sirve tal cual para firmar, y la línea de verify para verificar.
	j, err := security.NewJWTWithKeys(security.KeyConfig{Alg: security.AlgES256, SigningKey: vars["JWT_SIGNING_KEY"], SigningKID: vars["JWT_SIGNING_KID"]}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := j.Issue("u1", "user")
	var verifyLine string
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, vars["JWT_SIGNING_KID"]+"=") {
			verifyLine = l
		}
	}
	list, err := security.ParseVerifyKeys(verifyLine)
	if err != nil || len(list) != 1 {
		t.Fatalf("línea de verify = %q: %v", verifyLine, err)
	}
	fresh, _ := security.GenerateES256Key()
	verifier, err := security.NewJWTWithKeys(security.KeyConfig{Alg: security.AlgES256, SigningKey: security.EncodeOneLine(fresh.PrivatePEM), SigningKID: fresh.KID, VerifyKeys: list}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Parse(tok); err != nil {
		t.Errorf("la clave anterior no verifica con la línea impresa: %v", err)
	}
}

func TestJWTKeygenRefusesOverwriteAndBadArgs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jwt.env")
	if err := os.WriteFile(path, []byte("previo"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runJWTKeygen([]string{"--out", path}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "no se sobrescribe") {
		t.Errorf("sobrescribir: code=%d err=%s", code, errb.String())
	}
	if raw, _ := os.ReadFile(path); string(raw) != "previo" {
		t.Error("el archivo previo fue modificado")
	}
	for _, args := range [][]string{nil, {"--out", path, "extra"}, {"--out", filepath.Join(t.TempDir(), "x"), "--kid", "a b"}, {"--bogus"}} {
		if code := runJWTKeygen(args, &out, &errb); code != 2 {
			t.Errorf("args %v: code = %d", args, code)
		}
	}
	custom := filepath.Join(t.TempDir(), "c.env")
	out.Reset()
	if code := runJWTKeygen([]string{"--out", custom, "--kid", "2026-12-a"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "kid: 2026-12-a") {
		t.Errorf("kid propio: code=%d out=%s", code, out.String())
	}
}
