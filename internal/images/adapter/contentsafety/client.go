// Package contentsafety revisa imágenes con Azure AI Content Safety (spec 025,
// fase 2, RF-20 a RF-23) usando solo net/http (Art. VIII: sin SDK). Descarga
// la copia reducida que genera Cloudinary, la envía en base64 a
// POST {endpoint}/contentsafety/image:analyze y marca la imagen si alguna
// categoría llega al umbral de gravedad.
package contentsafety

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// APIVersion es la versión GA de Analyze Image que usa el adaptador.
const APIVersion = "2024-09-01"

// MaxImageBytes es el máximo que acepta Azure por imagen (4 MB).
const MaxImageBytes = 4 << 20

// defaultTimeout acota la descarga y el análisis de una imagen.
const defaultTimeout = 10 * time.Second

// Categories son las categorías que se piden (todas las de imágenes).
var Categories = []string{"Hate", "SelfHarm", "Sexual", "Violence"}

// Errores del adaptador. Ninguno lleva la llave ni la imagen.
var (
	ErrConfig        = errors.New("contentsafety: configuración inválida")
	ErrImageURL      = errors.New("contentsafety: la imagen no es de la nube configurada")
	ErrImageTooLarge = errors.New("contentsafety: la imagen supera 4 MB")
	ErrUnexpected    = errors.New("contentsafety: respuesta inesperada")
)

// Verdict es el resultado de revisar una imagen.
type Verdict struct {
	Flagged  bool
	Category string // la de mayor gravedad, si Flagged
	Severity int
}

// Client llama a Azure AI Content Safety.
type Client struct {
	endpoint    string // https://<recurso>.cognitiveservices.azure.com
	key         string
	minSeverity int
	imagePrefix string // solo se descargan imágenes con este prefijo
	http        *http.Client
}

// Option ajusta el cliente (pruebas).
type Option func(*Client)

// WithHTTPClient usa otro cliente HTTP (p. ej. el de httptest).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithImagePrefix cambia el origen permitido de las imágenes (pruebas).
func WithImagePrefix(prefix string) Option { return func(c *Client) { c.imagePrefix = prefix } }

// New crea el cliente. endpoint debe ser https; key no puede estar vacía;
// minSeverity es 2, 4 o 6. Solo se descargan imágenes de
// https://res.cloudinary.com/<cloudName>/ (sin SSRF).
func New(endpoint, key, cloudName string, minSeverity int, opts ...Option) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.User != nil {
		return nil, fmt.Errorf("%w: el endpoint debe ser una URL https", ErrConfig)
	}
	if key == "" || cloudName == "" || strings.ContainsAny(cloudName, "/?#") {
		return nil, fmt.Errorf("%w: faltan la llave o la nube de Cloudinary", ErrConfig)
	}
	if minSeverity != 2 && minSeverity != 4 && minSeverity != 6 {
		return nil, fmt.Errorf("%w: el umbral debe ser 2, 4 o 6", ErrConfig)
	}
	c := &Client{
		endpoint:    u.String(),
		key:         key,
		minSeverity: minSeverity,
		imagePrefix: "https://res.cloudinary.com/" + cloudName + "/",
		http:        &http.Client{Timeout: defaultTimeout},
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// String oculta la llave (Art. VI.5).
func (c *Client) String() string {
	return fmt.Sprintf("contentsafety.Client{endpoint:%s key:[REDACTED] minSeverity:%d}", c.endpoint, c.minSeverity)
}

// GoString cubre %#v.
func (c *Client) GoString() string { return c.String() }

type analyzeRequest struct {
	Image      imageData `json:"image"`
	Categories []string  `json:"categories"`
	OutputType string    `json:"outputType"`
}

type imageData struct {
	Content string `json:"content"`
}

type analyzeResponse struct {
	CategoriesAnalysis []struct {
		Category string `json:"category"`
		Severity *int   `json:"severity"`
	} `json:"categoriesAnalysis"`
}

// Scan descarga imageURL y la revisa. Cualquier fallo (descarga, Azure caído,
// cuota agotada, respuesta rara) es un error: quien llama falla cerrado.
func (c *Client) Scan(ctx context.Context, imageURL string) (Verdict, error) {
	img, err := c.download(ctx, imageURL)
	if err != nil {
		return Verdict{}, err
	}
	body, err := json.Marshal(analyzeRequest{
		Image:      imageData{Content: base64.StdEncoding.EncodeToString(img)},
		Categories: Categories,
		OutputType: "FourSeverityLevels",
	})
	if err != nil {
		return Verdict{}, fmt.Errorf("contentsafety: armar la petición: %w", err)
	}
	endpoint := c.endpoint + "/contentsafety/image:analyze?api-version=" + APIVersion
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Verdict{}, fmt.Errorf("contentsafety: crear la petición: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Ocp-Apim-Subscription-Key", c.key)
	res, err := c.http.Do(req)
	if err != nil {
		return Verdict{}, fmt.Errorf("contentsafety: analizar: %w", redact(err))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		// Ni el cuerpo ni el código de error de Azure se propagan: pueden
		// describir la petición. 429 es cuota o límite de tasa.
		return Verdict{}, fmt.Errorf("%w: estado %d", ErrUnexpected, res.StatusCode)
	}
	var out analyzeResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return Verdict{}, fmt.Errorf("%w: cuerpo inválido", ErrUnexpected)
	}
	if len(out.CategoriesAnalysis) == 0 {
		return Verdict{}, fmt.Errorf("%w: sin categorías", ErrUnexpected)
	}
	v := Verdict{Severity: -1}
	for _, a := range out.CategoriesAnalysis {
		if a.Severity == nil || *a.Severity < 0 {
			return Verdict{}, fmt.Errorf("%w: gravedad ausente", ErrUnexpected)
		}
		if *a.Severity > v.Severity {
			v.Severity, v.Category = *a.Severity, a.Category
		}
	}
	v.Flagged = v.Severity >= c.minSeverity
	if !v.Flagged {
		v.Category = ""
	}
	return v, nil
}

// download baja la imagen (solo del prefijo permitido, hasta MaxImageBytes).
func (c *Client) download(ctx context.Context, imageURL string) ([]byte, error) {
	if !strings.HasPrefix(imageURL, c.imagePrefix) || strings.Contains(imageURL[len(c.imagePrefix):], "..") {
		return nil, ErrImageURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("contentsafety: crear la descarga: %w", err)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("contentsafety: descargar la imagen: %w", redact(err))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: descarga con estado %d", ErrUnexpected, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("contentsafety: leer la imagen: %w", err)
	}
	if len(data) > MaxImageBytes {
		return nil, ErrImageTooLarge
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: imagen vacía", ErrUnexpected)
	}
	return data, nil
}

// redact quita la URL de un error de transporte (la de la imagen lleva el
// publicId, que no va a los logs).
func redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}
