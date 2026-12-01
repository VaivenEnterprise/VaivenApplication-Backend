package security

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Spec 024, fase 4: ES256 con kid y rotación sin corte. Las claves se generan
// en cada prueba; nunca hay PEM de prueba versionados.

func newKey(t *testing.T) GeneratedKey {
	t.Helper()
	k, err := GenerateES256Key()
	if err != nil {
		t.Fatalf("GenerateES256Key: %v", err)
	}
	return k
}

func es256(t *testing.T, k GeneratedKey, mutate func(*KeyConfig)) *JWT {
	t.Helper()
	cfg := KeyConfig{Alg: AlgES256, SigningKey: EncodeOneLine(k.PrivatePEM), SigningKID: k.KID}
	if mutate != nil {
		mutate(&cfg)
	}
	j, err := NewJWTWithKeys(cfg, 15*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTWithKeys: %v", err)
	}
	return j
}

func TestES256RoundTripAndKID(t *testing.T) {
	k := newKey(t)
	j := es256(t, k, nil)
	if j.Alg() != AlgES256 || j.KID() != k.KID {
		t.Fatalf("alg=%s kid=%s", j.Alg(), j.KID())
	}
	tok, err := j.IssueSessionAMR("u1", "admin", "fam", 3, []string{AMRPassword, AMROTP})
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, err := jwt.NewParser().ParseUnverified(tok, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header["alg"] != "ES256" || parsed.Header["kid"] != k.KID {
		t.Errorf("cabecera = %v", parsed.Header)
	}
	c, err := j.Parse(tok)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if c.UserID != "u1" || c.Role != "admin" || c.SessionID != "fam" || c.CredentialGeneration != 3 || !c.HasAMR(AMROTP) {
		t.Errorf("claims = %+v", c)
	}
}

func TestES256PEMFormats(t *testing.T) {
	k := newKey(t)
	for name, v := range map[string]string{
		"base64":         EncodeOneLine(k.PrivatePEM),
		"pem":            string(k.PrivatePEM),
		"pem con \\n":    strings.ReplaceAll(strings.TrimSpace(string(k.PrivatePEM)), "\n", `\n`),
		"base64 con esp": " " + EncodeOneLine(k.PrivatePEM) + "\n",
	} {
		if _, err := NewJWTWithKeys(KeyConfig{Alg: AlgES256, SigningKey: v, SigningKID: k.KID}, time.Minute); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestES256RotationWithoutCut(t *testing.T) {
	old, fresh := newKey(t), newKey(t)
	oldIssuer := es256(t, old, nil)
	oldTok, _ := oldIssuer.Issue("u1", "user")

	// Paso (a): la nueva firma y la anterior solo verifica.
	rotated := es256(t, fresh, func(c *KeyConfig) {
		c.VerifyKeys = []VerifyKey{{KID: old.KID, PublicPEM: EncodeOneLine(old.PublicPEM)}}
	})
	if _, err := rotated.Parse(oldTok); err != nil {
		t.Fatalf("token de la clave anterior rechazado durante la rotación: %v", err)
	}
	newTok, _ := rotated.Issue("u1", "user")
	if _, err := rotated.Parse(newTok); err != nil {
		t.Fatalf("token nuevo rechazado: %v", err)
	}
	if parsed, _, _ := jwt.NewParser().ParseUnverified(newTok, jwt.MapClaims{}); parsed.Header["kid"] != fresh.KID {
		t.Errorf("el token nuevo no lleva el kid nuevo")
	}
	// Una réplica aún con la clave anterior no conoce el kid nuevo: 401 hasta
	// que se despliegue (por eso la nueva pública va primero a verify; ver runbook).
	if _, err := oldIssuer.Parse(newTok); err == nil {
		t.Error("una réplica sin el kid nuevo aceptó el token")
	}

	// Paso (b): tras el TTL se quita la anterior y sus tokens dejan de valer.
	final := es256(t, fresh, nil)
	if _, err := final.Parse(oldTok); err == nil {
		t.Error("el token de la clave retirada sigue válido")
	}
	if _, err := final.Parse(newTok); err != nil {
		t.Errorf("token nuevo rechazado tras retirar la anterior: %v", err)
	}
}

func TestES256UnknownAndMissingKID(t *testing.T) {
	k, other := newKey(t), newKey(t)
	j := es256(t, k, nil)
	stranger := es256(t, other, nil)
	tok, _ := stranger.Issue("u1", "user")
	if _, err := j.Parse(tok); err != ErrInvalidToken {
		t.Errorf("kid desconocido: err = %v", err)
	}

	// Mismo kid pero otra clave: la firma no verifica.
	forged := es256(t, other, func(c *KeyConfig) { c.SigningKID = k.KID })
	tok, _ = forged.Issue("u1", "user")
	if _, err := j.Parse(tok); err == nil {
		t.Error("firma de otra clave con el kid correcto aceptada")
	}

	// Sin kid en la cabecera.
	priv, _ := ParseECPrivateKey(EncodeOneLine(k.PrivatePEM))
	noKID := signES(t, priv, "", validMap(j))
	if _, err := j.Parse(noKID); err == nil {
		t.Error("ES256 sin kid aceptado")
	}
	withKID := signES(t, priv, k.KID, validMap(j))
	if _, err := j.Parse(withKID); err != nil {
		t.Errorf("token ES256 manual válido rechazado: %v", err)
	}
}

func TestES256RejectsNoneAndAlgorithmConfusion(t *testing.T) {
	k := newKey(t)
	pubDER, _ := pem.Decode(k.PublicPEM)
	for name, j := range map[string]*JWT{
		"es256 puro":       es256(t, k, nil),
		"con transición":   es256(t, k, func(c *KeyConfig) { c.AcceptHS256, c.HMACSecret = true, testSecret }),
		"hs256 histórico":  mustHS(t),
		"con secret largo": es256(t, k, func(c *KeyConfig) { c.AcceptHS256, c.HMACSecret = true, strings.Repeat("z", 40) }),
	} {
		t.Run(name, func(t *testing.T) {
			m := validMap(j)
			// alg none, con y sin kid.
			for _, header := range []string{`{"alg":"none","typ":"JWT"}`, `{"alg":"none","kid":"` + k.KID + `"}`} {
				body, _ := jwtMapJSON(m)
				none := base64.RawURLEncoding.EncodeToString([]byte(header)) + "." + body + "."
				if _, err := j.Parse(none); err == nil {
					t.Errorf("alg none aceptado (%s)", header)
				}
			}
			// Confusión: HS256 con la clave pública (PEM, DER y base64) como secreto.
			for _, secret := range []string{string(k.PublicPEM), string(pubDER.Bytes), EncodeOneLine(k.PublicPEM)} {
				tok := jwt.NewWithClaims(jwt.SigningMethodHS256, m)
				tok.Header["kid"] = k.KID
				s, err := tok.SignedString([]byte(secret))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := j.Parse(s); err == nil {
					t.Error("token HS256 firmado con la clave pública aceptado")
				}
			}
			// Otros algoritmos: ES384 y RS256 no habilitados.
			p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
			tok := jwt.NewWithClaims(jwt.SigningMethodES384, m)
			tok.Header["kid"] = k.KID
			s, _ := tok.SignedString(p384)
			if _, err := j.Parse(s); err == nil {
				t.Error("ES384 aceptado")
			}
		})
	}
}

func TestES256RejectsHS256UnlessTransition(t *testing.T) {
	k := newKey(t)
	legacy, _ := NewJWT(testSecret, 15*time.Minute)
	hsTok, _ := legacy.Issue("u1", "user")

	pure := es256(t, k, nil)
	if _, err := pure.Parse(hsTok); err == nil {
		t.Error("ES256 puro aceptó un token HS256")
	}
	transition := es256(t, k, func(c *KeyConfig) { c.AcceptHS256, c.HMACSecret = true, testSecret })
	if _, err := transition.Parse(hsTok); err != nil {
		t.Errorf("transición: token HS256 rechazado: %v", err)
	}
	if tok, _ := transition.Issue("u1", "user"); tok == "" || transition.Alg() != AlgES256 {
		t.Error("en transición los tokens nuevos deben ser ES256")
	}
	// HS256 firmado con otro secreto sigue rechazado en transición.
	other, _ := NewJWT(testSecret+"-otra", time.Minute)
	bad, _ := other.Issue("u1", "user")
	if _, err := transition.Parse(bad); err == nil {
		t.Error("HS256 con otro secreto aceptado")
	}
}

func TestES256Expiration(t *testing.T) {
	k := newKey(t)
	j := es256(t, k, nil)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	j.now = func() time.Time { return now }
	tok, _ := j.Issue("u1", "user")
	j.now = func() time.Time { return now.Add(15*time.Minute + time.Second) }
	if _, err := j.Parse(tok); err == nil {
		t.Error("token vencido aceptado")
	}
	j.now = func() time.Time { return now.Add(14 * time.Minute) }
	if _, err := j.Parse(tok); err != nil {
		t.Errorf("token vigente rechazado: %v", err)
	}
}

func TestNewJWTWithKeysValidation(t *testing.T) {
	k, other := newKey(t), newKey(t)
	good := EncodeOneLine(k.PrivatePEM)
	rsaLike := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")}))
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	p384DER, _ := x509.MarshalPKCS8PrivateKey(p384)
	p384PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p384DER})

	tests := []struct {
		name string
		cfg  KeyConfig
		want string
	}{
		{"sin kid", KeyConfig{Alg: AlgES256, SigningKey: good}, "kid"},
		{"kid inválido", KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "a b"}, "kid"},
		{"sin clave", KeyConfig{Alg: AlgES256, SigningKID: "k1"}, "clave de firma"},
		{"basura", KeyConfig{Alg: AlgES256, SigningKey: "no-es-pem", SigningKID: "k1"}, "clave de firma"},
		{"pkcs8 roto", KeyConfig{Alg: AlgES256, SigningKey: rsaLike, SigningKID: "k1"}, "PKCS#8"},
		{"curva P-384", KeyConfig{Alg: AlgES256, SigningKey: string(p384PEM), SigningKID: "k1"}, "P-256"},
		{"pública como firma", KeyConfig{Alg: AlgES256, SigningKey: string(k.PublicPEM), SigningKID: "k1"}, "PRIVATE KEY"},
		{"verify kid repetido", KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "k1", VerifyKeys: []VerifyKey{{KID: "k1", PublicPEM: EncodeOneLine(other.PublicPEM)}}}, "repetido"},
		{"verify no PEM", KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "k1", VerifyKeys: []VerifyKey{{KID: "k0", PublicPEM: "xxx"}}}, "k0"},
		{"verify con privada", KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "k1", VerifyKeys: []VerifyKey{{KID: "k0", PublicPEM: EncodeOneLine(other.PrivatePEM)}}}, "PUBLIC KEY"},
		{"transición sin secreto", KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "k1", AcceptHS256: true}, "HS256"},
		{"alg desconocido", KeyConfig{Alg: "RS256"}, "no soportado"},
		{"hs256 con clave ES", KeyConfig{Alg: AlgHS256, HMACSecret: testSecret, SigningKey: good}, "HS256"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewJWTWithKeys(tt.cfg, time.Minute)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want que contenga %q", err, tt.want)
			}
			for _, secret := range []string{good, string(k.PrivatePEM)} {
				if strings.Contains(err.Error(), secret) {
					t.Error("el error revela la clave privada")
				}
			}
		})
	}
	if _, err := NewJWTWithKeys(KeyConfig{Alg: AlgES256, SigningKey: good, SigningKID: "k1"}, 0); err == nil {
		t.Error("TTL cero aceptado")
	}
	// HS256 explícito sigue funcionando igual que NewJWT.
	j, err := NewJWTWithKeys(KeyConfig{Alg: AlgHS256, HMACSecret: testSecret}, time.Minute)
	if err != nil || j.Alg() != AlgHS256 || j.KID() != "" {
		t.Fatalf("HS256: %v", err)
	}
	if tok, _ := j.Issue("u", "user"); tok == "" {
		t.Error("HS256 no emite")
	}
}

func TestParseVerifyKeys(t *testing.T) {
	a, b := newKey(t), newKey(t)
	list, err := ParseVerifyKeys(FormatVerifyKey(a.KID, a.PublicPEM) + " , " + FormatVerifyKey(b.KID, b.PublicPEM) + ",")
	if err != nil || len(list) != 2 || list[0].KID != a.KID || list[1].KID != b.KID {
		t.Fatalf("list = %+v err = %v", list, err)
	}
	if _, err := ParseECPublicKey(list[0].PublicPEM); err != nil {
		t.Errorf("round trip: %v", err)
	}
	if l, err := ParseVerifyKeys(""); err != nil || len(l) != 0 {
		t.Errorf("vacío = %v %v", l, err)
	}
	for _, bad := range []string{"sinigual", "=abc", "k 1=abc", "k1="} {
		if _, err := ParseVerifyKeys(bad); err == nil {
			t.Errorf("%q aceptado", bad)
		}
	}
}

func TestGenerateES256KeyUnique(t *testing.T) {
	a, b := newKey(t), newKey(t)
	if a.KID == b.KID || !ValidKID(a.KID) || len(a.KID) != 16 {
		t.Errorf("kid = %s / %s", a.KID, b.KID)
	}
	if !strings.Contains(string(a.PrivatePEM), "PRIVATE KEY") || strings.Contains(string(a.PublicPEM), "PRIVATE") {
		t.Error("PEM mal formados")
	}
}

func BenchmarkParseES256(b *testing.B) {
	k, err := GenerateES256Key()
	if err != nil {
		b.Fatal(err)
	}
	j, err := NewJWTWithKeys(KeyConfig{Alg: AlgES256, SigningKey: EncodeOneLine(k.PrivatePEM), SigningKID: k.KID}, time.Minute)
	if err != nil {
		b.Fatal(err)
	}
	tok, _ := j.Issue("u1", "user")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := j.Parse(tok); err != nil {
			b.Fatal(err)
		}
	}
}

func mustHS(t *testing.T) *JWT {
	t.Helper()
	j, err := NewJWT(testSecret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// validMap son claims válidos para j (emisor, audiencia, jti, iat y exp).
func validMap(j *JWT) jwt.MapClaims {
	now := j.now()
	return jwt.MapClaims{
		"iss": Issuer, "aud": []string{Audience}, "sub": "u1", "role": "user", "jti": "abc",
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(),
	}
}

func signES(t *testing.T, k *ecdsa.PrivateKey, kid string, c jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, c)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	s, err := tok.SignedString(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func jwtMapJSON(c jwt.MapClaims) (string, error) {
	raw, err := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw), err
}
