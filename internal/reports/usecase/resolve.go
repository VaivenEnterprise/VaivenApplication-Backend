package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notify"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reports/domain"
)

// Resolve aplica la decisión de adminID a un reporte abierto (RF-10, RF-11):
//   - dismiss: sin falta, solo cierra el reporte;
//   - hide_item: bloquea el objeto (items.Moderation.Block, CA-05) y avisa a su
//     dueño con content_removed; si el objeto ya no existe (su dueña se dio de
//     baja, spec 021) no hay nada que ocultar y el reporte se cierra;
//   - suspend_user: suspende 7 días (provisional, plan P-07) a la persona
//     reportada, al dueño del objeto o a quien escribió el mensaje, y la avisa
//     con sanction_applied.
//
// La acción se aplica antes de cerrar el reporte; como Block y Suspend son
// idempotentes, un fallo intermedio se puede reintentar. Si dos administradores
// resuelven a la vez, uno recibe 409 (el cierre es condicional).
func (s *Service) Resolve(ctx context.Context, adminID, reportID, action, note string) (View, error) {
	act, err := domain.ParseAction(action)
	if err != nil {
		return View{}, err
	}
	n, err := domain.NormalizeNote(note)
	if err != nil {
		return View{}, err
	}
	rep, err := s.d.Repo.ByID(ctx, reportID)
	if err != nil {
		return View{}, err
	}
	if rep.Status != domain.StatusOpen {
		return View{}, domain.ErrAlreadyResolved
	}
	if err := domain.CheckAction(act, rep.TargetType); err != nil {
		return View{}, err
	}
	// La acción (ocultar, suspender), el cierre del reporte y su registro de
	// auditoría van en una sola transacción (spec 020, RF-05); los avisos salen
	// solo tras confirmarla, porque la función puede repetirse. La nota de la
	// resolución nunca entra en la bitácora (RF-04).
	var (
		done    domain.Report
		notices []func(context.Context)
	)
	at := s.now()
	err = s.d.Audit.Do(ctx, adminID, audit.AdminResolveReport, func(tx context.Context) (string, error) {
		notices = notices[:0]
		var notice func(context.Context)
		var err error
		switch act {
		case domain.ActionHideItem:
			notice, err = s.hideItem(tx, rep)
		case domain.ActionSuspendUser:
			notice, err = s.suspendUser(tx, rep)
		}
		if err != nil {
			return "", err
		}
		if notice != nil {
			notices = append(notices, notice)
		}
		done, err = s.d.Repo.Resolve(tx, rep.ID, act.Resolve(), domain.Resolution{Action: act, Note: n, ByAdminID: adminID, At: at})
		if err != nil {
			return "", err
		}
		return rep.ID, nil
	})
	if err != nil {
		return View{}, err
	}
	for _, send := range notices {
		send(ctx) // el ctx de la petición, no el de la transacción ya cerrada
	}
	views, err := s.views(ctx, []domain.Report{done})
	if err != nil {
		return View{}, err
	}
	return views[0], nil
}

// hideItem bloquea el objeto y devuelve el aviso a su dueño, que el llamador
// envía tras confirmar la transacción con el contexto de la petición (nil si no hay a quién avisar).
func (s *Service) hideItem(ctx context.Context, rep domain.Report) (func(context.Context), error) {
	snap, err := s.d.Items.Snapshot(ctx, rep.TargetID)
	if err != nil {
		if mapNotFound(err) == domain.ErrTargetNotFound {
			// El objeto ya no existe (su dueña se dio de baja, spec 021, R-03): no
			// hay nada que ocultar ni a quién avisar, y el reporte se cierra.
			return nil, nil
		}
		return nil, err
	}
	if err := s.d.Items.Block(ctx, rep.TargetID); err != nil {
		return nil, mapNotFound(err)
	}
	return func(after context.Context) {
		s.notify(after, snap.OwnerID, notify.TypeContentRemoved, map[string]string{"itemId": rep.TargetID})
	}, nil
}

// suspendUser suspende a la persona y devuelve su aviso (se envía tras confirmar).
func (s *Service) suspendUser(ctx context.Context, rep domain.Report) (func(context.Context), error) {
	offender, err := s.offender(ctx, rep)
	if err != nil {
		return nil, err
	}
	until := s.now().Add(domain.SuspensionDays * 24 * time.Hour)
	if err := s.d.Admin.Suspend(ctx, offender, until); err != nil {
		return nil, mapNotFound(err)
	}
	return func(after context.Context) { s.notify(after, offender, notify.TypeSanctionApplied, nil) }, nil
}

// offender es la persona a la que apunta el reporte.
func (s *Service) offender(ctx context.Context, rep domain.Report) (string, error) {
	switch rep.TargetType {
	case domain.TargetUser:
		return rep.TargetID, nil
	case domain.TargetItem:
		snap, err := s.d.Items.Snapshot(ctx, rep.TargetID)
		if err != nil {
			return "", mapNotFound(err)
		}
		return snap.OwnerID, nil
	case domain.TargetMessage:
		ref, found, err := s.d.Messages.Reference(ctx, rep.TargetID)
		if err != nil {
			return "", fmt.Errorf("reports: leer mensaje: %w", err)
		}
		if !found {
			return "", domain.ErrTargetNotFound
		}
		return ref.SenderID, nil
	}
	return "", domain.ErrActionNotAllowed
}

// notify avisa a la persona; un fallo se registra y no deshace la decisión.
func (s *Service) notify(ctx context.Context, userID, typ string, data map[string]string) {
	if err := s.d.Notifier.Notify(ctx, userID, notify.Event{Type: typ, Data: data}); err != nil {
		s.d.Log.WarnContext(ctx, "reports: no se pudo enviar el aviso", "type", typ, "error", err)
	}
}
