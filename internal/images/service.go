// Package images arma la implementación de imágenes con los adaptadores de
// Cloudinary (spec 004, plan P-04). Solo lo importa cmd/api: las demás specs
// dependen de la interfaz port.Service (internal/images/port), que no arrastra
// infraestructura (Art. III). Los tipos viven en internal/images/domain.
package images

import (
	"context"
	"errors"
	"fmt"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/adapter/cloudinary"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/adapter/contentsafety"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/port"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/clock"
)

// Service es un alias de port.Service, la interfaz que importan las demás specs.
type Service = port.Service

// Config es la configuración de Cloudinary y de los límites (plan §5).
type Config struct {
	CloudName  string
	APIKey     string
	APISecret  string
	BaseFolder string
	MaxBytes   int64
	Clock      clock.Clock // nil = reloj del sistema
	// AdminOptions permite apuntar el cliente a un servidor de pruebas.
	AdminOptions []cloudinary.AdminOption
	// ContentSafety activa la revisión de imágenes sensibles (spec 025, fase
	// 2). nil = apagada.
	ContentSafety *ContentSafetyConfig
}

// ContentSafetyConfig configura Azure AI Content Safety.
type ContentSafetyConfig struct {
	Endpoint    string
	Key         string
	MinSeverity int // 2, 4 o 6
	// Options permite apuntar el cliente a un servidor de pruebas.
	Options []contentsafety.Option
}

// String oculta el API secret y la llave de Content Safety al imprimir la
// configuración (Art. VI.5).
func (c Config) String() string {
	return fmt.Sprintf("{CloudName:%s APIKey:%s APISecret:[REDACTED] BaseFolder:%s MaxBytes:%d ContentSafety:%t}",
		c.CloudName, c.APIKey, c.BaseFolder, c.MaxBytes, c.ContentSafety != nil)
}

// GoString cubre %#v.
func (c Config) GoString() string { return c.String() }

// New arma el servicio con los adaptadores de Cloudinary.
func New(cfg Config) (Service, error) {
	if cfg.Clock == nil {
		cfg.Clock = clock.System{}
	}
	signer, err := cloudinary.NewSigner(cfg.CloudName, cfg.APIKey, cfg.APISecret)
	if err != nil {
		return nil, err
	}
	admin, err := cloudinary.NewAdminClient(cfg.CloudName, cfg.APIKey, cfg.APISecret, cfg.AdminOptions...)
	if err != nil {
		return nil, err
	}
	urls, err := cloudinary.NewURLBuilder(cfg.CloudName, cfg.APIKey, cfg.APISecret, cfg.Clock)
	if err != nil {
		return nil, err
	}
	deps := usecase.Deps{
		Signer:     signer,
		Resources:  resources{admin: admin},
		URLs:       urls,
		BaseFolder: cfg.BaseFolder,
		MaxBytes:   cfg.MaxBytes,
		Now:        cfg.Clock.Now,
	}
	if cs := cfg.ContentSafety; cs != nil {
		client, err := contentsafety.New(cs.Endpoint, cs.Key, cfg.CloudName, cs.MinSeverity, cs.Options...)
		if err != nil {
			return nil, err
		}
		deps.Scanner = scanner{urls: urls, client: client}
		deps.Remover = resources{admin: admin}
	}
	return usecase.NewService(deps)
}

// scanner une la copia reducida de Cloudinary con Content Safety (spec 025,
// fase 2).
type scanner struct {
	urls   *cloudinary.URLBuilder
	client *contentsafety.Client
}

func (s scanner) Scan(ctx context.Context, img domain.Image) (usecase.ScanVerdict, error) {
	u, err := s.urls.ModerationURL(img)
	if err != nil {
		return usecase.ScanVerdict{}, err
	}
	v, err := s.client.Scan(ctx, u)
	if err != nil {
		return usecase.ScanVerdict{}, err
	}
	return usecase.ScanVerdict{Flagged: v.Flagged, Category: v.Category}, nil
}

// resources adapta el cliente de administración al puerto usecase.Resources.
type resources struct {
	admin *cloudinary.AdminClient
}

// Delete borra una imagen rechazada (spec 025, fase 2).
func (r resources) Delete(ctx context.Context, cloudinaryType, publicID string) error {
	if err := r.admin.DeleteResource(ctx, cloudinaryType, publicID); err != nil {
		return fmt.Errorf("images: %w", err)
	}
	return nil
}

func (r resources) Lookup(ctx context.Context, cloudinaryType, publicID string) (usecase.ResourceInfo, error) {
	res, err := r.admin.GetResource(ctx, cloudinaryType, publicID)
	if errors.Is(err, cloudinary.ErrResourceNotFound) {
		return usecase.ResourceInfo{}, usecase.ErrResourceNotFound
	}
	if err != nil {
		return usecase.ResourceInfo{}, fmt.Errorf("images: %w", err)
	}
	return usecase.ResourceInfo{Format: res.Format, Width: res.Width, Height: res.Height, Bytes: res.Bytes}, nil
}

// NewDestroyer arma el borrador de imágenes sobre la Admin API de Cloudinary
// (spec 021). Es independiente de Service: no cambia su interfaz.
func NewDestroyer(cfg Config) (port.Destroyer, error) {
	admin, err := cloudinary.NewAdminClient(cfg.CloudName, cfg.APIKey, cfg.APISecret, cfg.AdminOptions...)
	if err != nil {
		return nil, err
	}
	return destroyer{admin: admin}, nil
}

// destroyer adapta AdminClient.DeleteResource al puerto port.Destroyer.
type destroyer struct {
	admin *cloudinary.AdminClient
}

func (d destroyer) Destroy(ctx context.Context, deliveryType, publicID string) error {
	if err := d.admin.DeleteResource(ctx, deliveryType, publicID); err != nil {
		return fmt.Errorf("images: %w", err)
	}
	return nil
}
