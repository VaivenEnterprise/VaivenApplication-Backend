package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// errAvatarsUnavailable: la API no tiene servicio de imágenes configurado.
var errAvatarsUnavailable = shared.NewUnavailable("No pudimos procesar la foto por ahora. Intenta de nuevo en unos minutos.")

// Me devuelve la cuenta de la persona autenticada. Si la cuenta ya no existe
// o se dio de baja, el token de acceso ya no sirve: ErrInvalidSession.
func (s *Service) Me(ctx context.Context, userID string) (domain.User, error) {
	u, err := s.d.Users.ByID(ctx, userID)
	if err != nil {
		if domain.Is(err, domain.ErrUserNotFound) {
			return domain.User{}, domain.ErrInvalidSession
		}
		return domain.User{}, fmt.Errorf("auth: me: %w", err)
	}
	if !u.IsActive() {
		return domain.User{}, domain.ErrInvalidSession
	}
	return u, nil
}

// UpdateProfile cambia nombre, teléfono, foto de perfil y biografía (RF-08;
// spec 025). Solo aplica los campos presentes; Clear* los quita.
//
// La foto se verifica con Cloudinary ANTES de la transacción (llamada de red).
// Dentro de la transacción se lee la foto actual, se guarda el cambio y, si la
// foto cambió o se quitó, se encola en la bandeja de salida (spec 021) el
// borrado de la anterior. Si dos cambios compiten, la transacción reintenta y
// ninguna foto queda sin su job de borrado (RNF-03).
func (s *Service) UpdateProfile(ctx context.Context, userID string, in ProfileChanges) (domain.User, error) {
	in.AvatarImage = nil // solo lo llena este caso de uso
	if err := s.validateProfile(ctx, &in); err != nil {
		return domain.User{}, err
	}
	if in.Avatar != nil {
		img, err := s.resolveAvatar(ctx, userID, *in.Avatar)
		if err != nil {
			return domain.User{}, err
		}
		in.AvatarImage = &img
	}

	var out domain.User
	err := s.d.Tx.Do(ctx, func(tx context.Context) error {
		changes := in
		old, err := s.d.Users.ByID(tx, userID)
		if err != nil {
			return err
		}
		if !old.IsActive() {
			return domain.ErrUserNotFound
		}
		if changes.AvatarImage != nil && old.Avatar != nil && old.Avatar.PublicID == changes.AvatarImage.PublicID {
			changes.AvatarImage = nil // la misma foto: nada que cambiar ni borrar
		}
		if changes.ClearAvatar && old.Avatar == nil {
			changes.ClearAvatar = false
		}
		u, err := s.d.Users.UpdateProfile(tx, userID, changes, s.now())
		if err != nil {
			return err
		}
		if old.Avatar != nil && (changes.AvatarImage != nil || changes.ClearAvatar) {
			if err := s.enqueueAvatarDeletion(tx, userID, old.Avatar.PublicID); err != nil {
				return err
			}
		}
		out = u
		return nil
	})
	if err != nil {
		if domain.Is(err, domain.ErrUserNotFound) {
			return domain.User{}, domain.ErrInvalidSession
		}
		return domain.User{}, fmt.Errorf("auth: actualizar perfil: %w", err)
	}
	return out, nil
}

// validateProfile normaliza y valida los campos de PATCH /me, y revisa la
// biografía con la moderación. Una biografía vacía equivale a quitarla.
func (s *Service) validateProfile(ctx context.Context, in *ProfileChanges) error {
	if in.Bio != nil && !in.ClearBio {
		bio := domain.NormalizeBio(*in.Bio)
		if bio == "" {
			in.Bio, in.ClearBio = nil, true
		} else {
			in.Bio = &bio
		}
	}
	var details []shared.Detail
	if in.DisplayName == nil && in.Phone == nil && !in.ClearPhone &&
		in.Avatar == nil && !in.ClearAvatar && in.Bio == nil && !in.ClearBio {
		details = append(details, shared.Detail{Field: "body", Issue: "envía displayName, phone, avatar o bio"})
	}
	if in.DisplayName != nil {
		name := domain.NormalizeDisplayName(*in.DisplayName)
		in.DisplayName = &name
		details = append(details, domain.ValidateDisplayName(name)...)
	}
	if in.Phone != nil && !in.ClearPhone {
		details = append(details, domain.ValidatePhone(*in.Phone)...)
	}
	if in.ClearAvatar {
		in.Avatar = nil
	}
	if in.Bio != nil {
		details = append(details, domain.ValidateBio(*in.Bio)...)
	}
	if len(details) > 0 {
		return shared.NewValidation(messageInvalidData, details...)
	}
	if in.DisplayName != nil {
		if err := s.moderateText(ctx, "displayName", *in.DisplayName); err != nil {
			return err
		}
	}
	if in.Bio != nil {
		return s.moderateText(ctx, "bio", *in.Bio)
	}
	return nil
}

// moderateText revisa un texto público (nombre visible o biografía) con
// moderation.Checker, que rechaza también groserías y lenguaje discriminatorio
// (spec 025, fase 2). Un texto rechazado es validation_failed en field; si la
// moderación falla, el texto no pasa.
func (s *Service) moderateText(ctx context.Context, field, text string) error {
	res, err := s.d.Moderation.Check(ctx, text)
	if err != nil {
		return fmt.Errorf("auth: moderación de %s: %w", field, err)
	}
	if !res.Allowed {
		reason := res.Reason
		if reason == "" {
			reason = "contiene contenido no permitido"
		}
		return shared.NewValidation("El texto no cumple las reglas de contenido.", shared.Detail{Field: field, Issue: reason})
	}
	return nil
}

// resolveAvatar verifica con Cloudinary que la foto sea de userID y del
// propósito avatar (spec 025, RF-02; anti-IDOR por carpeta, Art. 6.10).
func (s *Service) resolveAvatar(ctx context.Context, userID string, ref images.Ref) (images.Image, error) {
	if s.d.Avatars == nil {
		return images.Image{}, errAvatarsUnavailable
	}
	imgs, err := s.d.Avatars.Resolve(ctx, userID, images.PurposeAvatar, "avatar", []images.Ref{ref})
	if err != nil {
		return images.Image{}, avatarDetails(err)
	}
	if len(imgs) != 1 {
		return images.Image{}, fmt.Errorf("auth: foto de perfil: se esperaba una imagen, llegaron %d", len(imgs))
	}
	return imgs[0], nil
}

// avatarDetails renombra el campo de los detalles de Resolve (avatar[0].publicId)
// al del contrato (avatar.publicId).
func avatarDetails(err error) error {
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeValidation {
		return err
	}
	details := make([]shared.Detail, 0, len(de.Details))
	for _, d := range de.Details {
		if strings.HasPrefix(d.Field, "avatar[0]") {
			d.Field = "avatar" + strings.TrimPrefix(d.Field, "avatar[0]")
		}
		details = append(details, d)
	}
	return shared.NewValidation(de.Message, details...)
}

// enqueueAvatarDeletion encola el borrado de una foto de perfil en Cloudinary
// (job «image» de la spec 021, con reintento). Sin bandeja no se puede
// garantizar el borrado: falla y no cambia nada.
func (s *Service) enqueueAvatarDeletion(tx context.Context, userID, publicID string) error {
	if s.d.Jobs == nil {
		return errors.New("auth: sin bandeja de salida para borrar la foto anterior")
	}
	now := s.now()
	job := Job{UserID: userID, Kind: domain.JobImage, Image: avatarRef(publicID), NextAttemptAt: now}
	if err := s.d.Jobs.Enqueue(tx, []Job{job}, now); err != nil {
		return fmt.Errorf("encolar borrado de la foto anterior: %w", err)
	}
	return nil
}

// avatarRef es la referencia de borrado de una foto de perfil (siempre pública).
func avatarRef(publicID string) *ImageRef {
	return &ImageRef{PublicID: publicID, Delivery: images.DeliveryPublic.CloudinaryType()}
}

// AvatarURLs calcula url y thumbUrl de la foto de perfil al responder. Sin
// servicio de imágenes devuelve false y la respuesta omite la foto.
func (s *Service) AvatarURLs(img images.Image) (images.URLs, bool) {
	if s.d.Avatars == nil {
		return images.URLs{}, false
	}
	u, err := s.d.Avatars.URLs(img)
	if err != nil {
		return images.URLs{}, false
	}
	return u, true
}

// PublicProfile devuelve el perfil público de cualquier cuenta, también de una
// dada de baja («Cuenta eliminada», RF-09).
func (s *Service) PublicProfile(ctx context.Context, id string) (domain.PublicUser, error) {
	u, err := s.d.Users.ByID(ctx, id)
	if err != nil {
		if domain.Is(err, domain.ErrUserNotFound) {
			return domain.PublicUser{}, domain.ErrUserNotFound
		}
		return domain.PublicUser{}, fmt.Errorf("auth: perfil público: %w", err)
	}
	return u.Public(), nil
}
