package config

import (
	"net/url"
	"strconv"
	"strings"
)

// Images son los límites de imágenes (spec 004, plan §5; POL-13) y la
// revisión de contenido sensible (spec 025, fase 2).
type Images struct {
	// MaxBytes es el tamaño máximo por imagen (5 MB por defecto).
	MaxBytes int64
	// SignaturesPerHour es el límite de firmas por persona y por hora (RF-04).
	SignaturesPerHour int
	// ContentSafety es Azure AI Content Safety; apagado sin endpoint.
	ContentSafety ContentSafety
}

// ContentSafety configura la revisión de imágenes sensibles (spec 025, fase 2,
// RF-25). La llave nunca se imprime (Secret).
type ContentSafety struct {
	Endpoint    string
	Key         Secret
	MinSeverity int // 2, 4 o 6
}

// Enabled indica si la revisión está activa.
func (c ContentSafety) Enabled() bool { return c.Endpoint != "" }

// azureAIHostSuffix es el dominio de los recursos de Azure AI.
const azureAIHostSuffix = ".cognitiveservices.azure.com"

// loadImages lee IMAGE_MAX_BYTES, IMAGE_SIGNATURE_PER_HOUR y CONTENT_SAFETY_*.
func loadImages(r *reader) Images {
	return Images{
		MaxBytes:          int64(r.positiveInt("IMAGE_MAX_BYTES", 5*1024*1024)),
		SignaturesPerHour: r.positiveInt("IMAGE_SIGNATURE_PER_HOUR", 30),
		ContentSafety:     loadContentSafety(r),
	}
}

// loadContentSafety exige endpoint y llave juntos; el endpoint debe ser
// https://<recurso>.cognitiveservices.azure.com (sin ruta ni query), para no
// enviar las imágenes ni la llave a otro sitio.
func loadContentSafety(r *reader) ContentSafety {
	c := ContentSafety{
		Endpoint: strings.TrimRight(r.text("CONTENT_SAFETY_ENDPOINT", ""), "/"),
		Key:      Secret(r.text("CONTENT_SAFETY_KEY", "")),
	}
	sev, _ := strconv.Atoi(r.oneOf("CONTENT_SAFETY_MIN_SEVERITY", "4", "2", "4", "6"))
	c.MinSeverity = sev
	switch {
	case c.Endpoint == "" && c.Key == "":
		return c
	case c.Endpoint == "":
		r.fail("CONTENT_SAFETY_ENDPOINT", "obligatoria si hay CONTENT_SAFETY_KEY")
	case c.Key == "":
		r.fail("CONTENT_SAFETY_KEY", "obligatoria si hay CONTENT_SAFETY_ENDPOINT")
	}
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Path != "" && u.Path != "/") || !strings.HasSuffix(u.Hostname(), azureAIHostSuffix) || u.Port() != "" {
			r.fail("CONTENT_SAFETY_ENDPOINT", "debe ser https://<recurso>"+azureAIHostSuffix)
		}
	}
	return c
}
