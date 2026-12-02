package http

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/respond"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// defaultVerifiedAppURL abre la app en el login (spec 026, RF-07); coincide
// con config.DefaultVerifiedAppURL.
const defaultVerifiedAppURL = "vaiven://login?verified=1"

// linkPageCSP solo permite los estilos en línea de la página: sin scripts,
// formularios, marcos ni recursos externos (RNF-03).
const linkPageCSP = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// safeAppURL devuelve raw si es un destino permitido para el botón de la
// página (la app, Expo Go o una página https); si no, el destino por defecto.
// Repite la validación de la configuración para no confiar en quien arma el
// módulo (defensa en profundidad).
func safeAppURL(raw string) string {
	if raw == "" || strings.ContainsAny(raw, "\"'<> \r\n\t\\") {
		return defaultVerifiedAppURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return defaultVerifiedAppURL
	}
	switch u.Scheme {
	case "vaiven", "exp", "exps", "https":
		return raw
	}
	return defaultVerifiedAppURL
}

type linkPageData struct {
	OK     bool
	AppURL template.URL // ya validada por la configuración (esquemas permitidos)
}

// linkPage es la página que ve la persona al tocar «Verificar mi correo».
var linkPage = template.Must(template.New("link").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>VAIVÉN</title></head>
<body style="margin:0;padding:24px;background:#FAF6F0;font-family:Arial,Helvetica,sans-serif;color:#1c1715;text-align:center">
<main style="max-width:420px;margin:48px auto;background:#fff;border-radius:12px;padding:32px">
{{if .OK}}<h1 style="font-size:22px">¡Listo! Tu correo está verificado.</h1>
<p style="font-size:16px;line-height:24px">Ya puedes iniciar sesión en VAIVÉN.</p>
{{else}}<h1 style="font-size:22px">Este enlace ya no sirve</h1>
<p style="font-size:16px;line-height:24px">Venció, ya se usó o llegó un correo más nuevo. Abre la app e inicia sesión: te enviaremos otro enlace.</p>
{{end}}<p style="margin-top:28px"><a href="{{.AppURL}}" style="display:inline-block;background:#1c1715;color:#fff;text-decoration:none;font-weight:bold;font-size:16px;padding:14px 28px;border-radius:8px">Abrir VAIVÉN</a></p>
</main></body></html>
`))

// verifyLink atiende GET /auth/email-verification/link (spec 026, RF-07). No
// registra el token ni el resultado detallado (RNF-03).
func (h emailHandlers) verifyLink(w http.ResponseWriter, r *http.Request) {
	err := h.svc.VerifyLink(r.Context(), r.URL.Query().Get("t"))
	if err != nil && !domain.Is(err, usecase.ErrInvalidEmailCode) {
		respond.Error(w, r, err) // 503: no se pudo verificar ahora
		return
	}
	var page bytes.Buffer
	// #nosec G203 -- h.appURL pasó por safeAppURL (esquemas vaiven, exp, exps o https, sin comillas ni espacios).
	if err := linkPage.Execute(&page, linkPageData{OK: err == nil, AppURL: template.URL(h.appURL)}); err != nil {
		respond.Error(w, r, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Content-Security-Policy", linkPageCSP)
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("X-Robots-Tag", "noindex")
	if err == nil {
		// Vuelve sola a la app tras un momento; el botón queda por si el
		// navegador no abre la app.
		hd.Set("Refresh", "1; url="+h.appURL)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page.Bytes())
}

// resendVerificationRequest es el cuerpo de POST /auth/email-verification/resend.
type resendVerificationRequest struct {
	Email string `json:"email" validate:"required,max=254"`
}

// resendVerification atiende POST /auth/email-verification/resend (spec 026,
// RF-08): 202 siempre que el correo tenga forma válida.
func (h emailHandlers) resendVerification(w http.ResponseWriter, r *http.Request) {
	var in resendVerificationRequest
	if err := h.dec.decode(r.Body, &in); err != nil {
		respond.Error(w, r, err)
		return
	}
	if h.allow(w, r, domain.PurposeEmailVerification, "resend:"+domain.NormalizeEmail(in.Email), false) {
		emailResult(w, r, h.svc.ResendVerification(r.Context(), in.Email), http.StatusAccepted)
	}
}
