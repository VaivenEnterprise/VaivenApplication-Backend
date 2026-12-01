package usecase

import (
	"context"
	"errors"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/domain"
)

// Report registra que el solicitante pagó la etapa: pending → reported (RF-07).
// Avisa al propietario. El QR de entrega o devolución no interviene.
func (s *Service) Report(ctx context.Context, v Viewer, bookingID string, stage bookings.Stage, note *string) error {
	if !domain.ValidStage(stage) {
		return bookings.ErrNotFound
	}
	b, err := s.load(ctx, v, bookingID)
	if err != nil {
		return err
	}
	c, err := domain.PlanReport(b, v.ID, stage, note, s.now())
	if err != nil {
		return err
	}
	if err := s.apply(ctx, v, audit.PaymentReport, b.ID, c, func(fresh bookings.Booking) error {
		_, err := domain.PlanReport(fresh, v.ID, stage, note, c.At)
		return err
	}); err != nil {
		return err
	}
	s.notifyUser(ctx, b.OwnerID, "payment_reported", "Pago reportado",
		"El solicitante informó que realizó un pago. Confírmalo cuando lo recibas.", b.ID, b.ItemID)
	return nil
}

// apply guarda el cambio de forma atómica. Si otra petición cambió el pago a la
// vez, vuelve a leer la reserva y devuelve el error preciso de la misma regla.
// El cambio y su registro de auditoría van en una sola transacción (spec 020,
// RF-05): sin registro no hay cambio (503). El registro lleva solo el id de la
// reserva, nunca el monto ni la nota.
func (s *Service) apply(ctx context.Context, v Viewer, action audit.Action, bookingID string, c domain.Change, recheck func(bookings.Booking) error) error {
	return s.d.Audit.Do(ctx, v.ID, action, func(tx context.Context) (string, error) {
		err := s.d.Repo.ChangePayment(tx, bookingID, c)
		if err == nil || !errors.Is(err, ErrNoMatch) {
			return bookingID, err
		}
		fresh, loadErr := s.load(tx, v, bookingID)
		if loadErr != nil {
			return "", loadErr
		}
		if ruleErr := recheck(fresh); ruleErr != nil {
			return "", ruleErr
		}
		return "", domain.ErrWrongBookingStatus
	})
}
