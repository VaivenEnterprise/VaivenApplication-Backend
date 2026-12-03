// Command api inicia el servidor HTTP de VAIVÉN. Solo cablea dependencias; la
// lógica de negocio vive en internal/ (spec 002, plan §4.6; Art. III).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	apihttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/docs"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/handler"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/middleware"
	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ai/adapter/gemini"
	aimongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ai/adapter/mongo"
	aiopenai "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ai/adapter/openai"
	aidomain "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ai/domain"
	assistanthttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/assistant/adapter/http"
	assistantmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/assistant/adapter/mongo"
	assistantsearch "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/assistant/adapter/search"
	assistantusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/assistant/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	authhttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/http"
	authimages "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/imagedestroyer"
	authmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/mongo"
	authnotices "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/notices"
	authsmtp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/smtp"
	authdomain "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	authjobs "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/jobs"
	authusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	bookingshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/adapter/http"
	bookingsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/jobs"
	bookingsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/usecase"
	chathttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/chat/adapter/http"
	chatmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/chat/adapter/mongo"
	chatusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/chat/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
	handoverhttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/handover/adapter/http"
	handovermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/handover/adapter/mongo"
	handoverusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/handover/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images"
	imageshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/adapter/http"
	imgport "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/port"
	incidentshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/incidents/adapter/http"
	incidentsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/incidents/adapter/mongo"
	incidentsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/incidents/usecase"
	itemshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/items/adapter/http"
	itemsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/items/adapter/mongo"
	itemsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/items/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/moderation"
	notificationsexpo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notifications/adapter/expo"
	notificationshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notifications/adapter/http"
	notificationsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notifications/adapter/mongo"
	notificationsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notifications/usecase"
	notificationsworker "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notifications/worker"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/notify"
	paymentshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/adapter/http"
	paymentsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/adapter/mongo"
	paymentsdomain "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/domain"
	paymentsjobs "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/jobs"
	paymentsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/payments/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/logger"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/mongodb"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/telemetry"
	ratingshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ratings/adapter/http"
	ratingsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ratings/adapter/mongo"
	ratingsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/ratings/usecase"
	recohttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reco/adapter/http"
	recomongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reco/adapter/mongo"
	recosearch "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reco/adapter/search"
	recousecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reco/usecase"
	reportshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reports/adapter/http"
	reportsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reports/adapter/mongo"
	reportsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/reports/usecase"
	sanctionshttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/sanctions/adapter/http"
	sanctionsmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/sanctions/adapter/mongo"
	sanctionsusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/sanctions/usecase"
	searchhttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/adapter/http"
	searchmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/adapter/mongo"
	searchusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/search/usecase"
	suggesthttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/suggest/adapter/http"
	suggestusecase "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/suggest/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/usecase/cache"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/usecase/ratelimit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/usecase/revocation"
)

const (
	serviceName = "vaiven-backend"
	devVersion  = "dev"

	// Límite global por IP (Art. XIV.2). Provisional: las specs funcionales
	// fijarán límites por política (POL-11, intentos de inicio de sesión).
	rateLimitWindow = time.Minute
)

// version la inyecta el build con -ldflags "-X main.version=..." (make build).
// Es la única variable global: el enlazador no puede asignar una constante.
var version = devVersion

// semver la inyecta el build con -ldflags "-X main.semver=..." (APP_SEMVER).
// Es opcional: vacía en las compilaciones por commit.
var semver string

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run carga la configuración, conecta, sirve y, al recibir SIGINT o SIGTERM,
// cierra el servidor y MongoDB en orden. Devuelve nil si el cierre fue limpio.
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("no se pudo iniciar: %w", err)
	}

	log, err := logger.New(cfg.LogLevel.String(), cfg.AppEnv)
	if err != nil {
		return fmt.Errorf("no se pudo iniciar el logger: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Trazas de OpenTelemetry al log (spec 027, fase 2): sin colector ni
	// servicio de pago; las llamadas HTTP salientes de los clientes que usan
	// http.DefaultTransport también quedan trazadas.
	if cfg.Telemetry.Enabled {
		shutdownTraces := telemetry.Setup(telemetry.Config{
			SampleRatio: cfg.Telemetry.SampleRatio, SlowThreshold: cfg.Telemetry.SlowThreshold, Log: log,
		})
		defer func() { _ = shutdownTraces(context.Background()) }()
		http.DefaultTransport = telemetry.WrapTransport(http.DefaultTransport)
		log.Info("trazas activas", "muestreo", cfg.Telemetry.SampleRatio, "lentas", cfg.Telemetry.SlowThreshold)
	}

	if cfg.DataTLSAllowPlaintext {
		log.Warn("DATA_TLS_ALLOW_PLAINTEXT activo: MongoDB o Redis sin TLS; es temporal (spec 024)")
	}
	mc, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoConnectTimeout, mongodb.WithTLSCAFile(cfg.MongoTLSCAFile))
	if err != nil {
		return fmt.Errorf("no se pudo conectar a MongoDB: %w", err)
	}
	// Corre después del Shutdown del servidor (o ante un error temprano).
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := mc.Disconnect(dctx); err != nil {
			log.Error("error al cerrar MongoDB", "error", err)
		}
	}()

	db := mc.Database(cfg.MongoDB)
	// Validación $jsonSchema (constitución §6.6) antes de los índices: crear
	// la colección con el validador solo requiere readWrite; aplicarlo a una
	// existente (collMod) requiere dbAdmin y, sin permiso, se avisa y se sigue.
	schemas, err := authmongo.EnsureSchemas(ctx, db)
	if err != nil {
		return fmt.Errorf("no se pudo aplicar la validación de MongoDB: %w", err)
	}
	log.Info("validación $jsonSchema", "creadas", schemas.Created, "actualizadas", schemas.Updated, "sin_cambios", schemas.Unchanged)
	for _, s := range schemas.Skipped {
		log.Warn("validación $jsonSchema no aplicada; aplícala con un usuario dbAdmin (docs/servicios.md)", "detalle", s)
	}
	itemsSchema, err := itemsmongo.EnsureSchema(ctx, db)
	if err != nil {
		return fmt.Errorf("no se pudo aplicar la validación de items: %w", err)
	}
	if itemsSchema == itemsmongo.SchemaSkipped {
		log.Warn("validación $jsonSchema de items no aplicada; aplícala con un usuario dbAdmin (docs/servicios.md)")
	} else {
		log.Info("validación $jsonSchema de items", "resultado", string(itemsSchema))
	}
	// Validadores de campos opcionales del resto de colecciones (spec 021, T008):
	// en el despliegue A solo avisan (warn); sin dbAdmin se omiten como los demás.
	optionals, err := adaptermongo.EnsureOptionalFieldValidators(ctx, db, adaptermongo.OptionalFieldsAction)
	if err != nil {
		return fmt.Errorf("no se pudo aplicar la validación de campos opcionales: %w", err)
	}
	log.Info("validación de campos opcionales", "accion", adaptermongo.OptionalFieldsAction,
		"creadas", optionals.Created, "actualizadas", optionals.Updated, "sin_cambios", optionals.Unchanged)
	if len(optionals.Skipped) > 0 {
		log.Warn("validación de campos opcionales no aplicada; aplícala con un usuario dbAdmin (docs/servicios.md)", "colecciones", optionals.Skipped)
	}
	userRepo := authmongo.NewUserRepo(db)
	// Cifrado por campo del teléfono (spec 024, T031): con llave descifra lo ya
	// cifrado; con PII_ENCRYPTION_ENABLED también cifra al escribir.
	if cfg.Auth.PIIEncryptionKey != "" {
		piiCipher, err := security.NewPIICipher(cfg.Auth.PIIEncryptionKey.Reveal(), cfg.Auth.PIIEncryptionKeyPrevious.Reveal())
		if err != nil {
			return fmt.Errorf("no se pudo configurar el cifrado de datos personales: %w", err)
		}
		userRepo.WithPIICipher(piiCipher, cfg.Auth.PIIEncryptionEnabled)
	}
	// Spec 026, RF-10: con la verificación obligatoria, las cuentas de antes del
	// corte quedan verificadas (idempotente; corre en cada réplica sin choque).
	// Un fallo no impide arrancar: se reintenta en el próximo inicio.
	if cfg.SMTP.VerificationRequired {
		if n, err := userRepo.VerifyExistingBefore(ctx, cfg.SMTP.VerifyExistingBefore, time.Now()); err != nil {
			log.Warn("no se pudieron dar por verificadas las cuentas existentes; se reintenta al reiniciar", "error", err)
		} else {
			log.Info("cuentas existentes dadas por verificadas", "cuentas", n, "corte", cfg.SMTP.VerifyExistingBefore)
		}
	}
	refreshRepo := authmongo.NewRefreshRepo(db)
	emailRepo := authmongo.NewEmailChallengeRepo(db)
	// Bandeja de salida de la baja de cuenta (spec 021): sus índices se crean
	// junto con los demás.
	deletionJobsRepo := authmongo.NewDeletionJobs(db)
	itemRepo := itemsmongo.NewItemRepo(db)
	// Los índices de búsqueda (006) van después de los de items (005).
	bookingRepo := bookingsmongo.NewRepo(db)
	convRepo, msgRepo := chatmongo.NewConversationRepo(db), chatmongo.NewMessageRepo(db)
	paymentsRepo := paymentsmongo.NewRepo(db)
	// Confianza (spec 010): la calificación actualiza el promedio del perfil en
	// la misma transacción, por eso el repositorio recibe users.Admin.
	ratingsRepo := ratingsmongo.NewRepo(db, userRepo)
	incidentsRepo := incidentsmongo.NewRepo(db)
	sanctionsRepo := sanctionsmongo.NewRepo(db)
	// Avisos, tokens de push y reportes (spec 011).
	notificationsRepo := notificationsmongo.NewNotificationRepo(db)
	pushTokensRepo := notificationsmongo.NewTokenRepo(db)
	reportsRepo := reportsmongo.NewRepo(db)
	// Contador de uso de la IA (spec 014, T004): sus índices se crean aunque la
	// IA esté apagada, para que `admin indexes` coincida con el catálogo.
	aiUsageRepo := aimongo.NewUsageRepo(db)
	aiConversationsRepo := assistantmongo.NewConversationRepo(db)
	// Eventos de las recomendaciones (spec 015, T003): sus índices se crean aunque
	// RECO_ENABLED esté apagado, por la misma razón.
	recoInteractionsRepo := recomongo.NewInteractionRepo(db)
	if err := adaptermongo.EnsureAll(ctx, userRepo, refreshRepo, emailRepo, deletionJobsRepo, itemRepo, searchmongo.NewIndexes(db), bookingRepo, convRepo, msgRepo, paymentsRepo,
		ratingsRepo, incidentsRepo, sanctionsRepo, notificationsRepo, pushTokensRepo, reportsRepo, aiUsageRepo, aiConversationsRepo, recoInteractionsRepo); err != nil {
		return fmt.Errorf("no se pudieron crear los índices: %w", err)
	}

	// Redis es obligatorio en staging y production (lo exige config); en local
	// es opcional. Sin Redis el límite es local y /readyz informa "degradado".
	var redisPinger handler.Pinger
	var limiter ratelimit.Limiter = redis.NewMemoryLimiter()
	// Caché de la IA (spec 014, RF-15): solo con Redis; sin Redis el asistente
	// llama siempre al modelo (nada se guarda en la memoria del proceso, Art. XIV.1).
	var aiCache cache.Cache
	// Revocación inmediata de tokens de acceso (spec 018, C-12): en Redis para
	// que todas las réplicas la vean; sin Redis (solo en local), en memoria.
	var revocations revocation.Store = redis.NewMemoryRevocations()
	if cfg.Redis.Enabled() {
		rc, err := redis.NewClient(cfg.Redis.URL.Reveal(), cfg.AppEnv, redis.WithTLSCAFile(cfg.Redis.TLSCAFile))
		if err != nil {
			return fmt.Errorf("no se pudo configurar Redis: %w", err)
		}
		defer func() { _ = rc.Close() }()
		if err := rc.Ping(ctx); err != nil {
			// Redis nunca tumba la API (Art. XIV.2): se arranca degradado.
			log.Warn("Redis no responde al arrancar; se sigue en modo degradado", "error", err)
		}
		redisPinger = rc
		limiter = redis.NewLimiter(rc)
		aiCache = redis.NewCache(rc)
		revocations = redis.NewRevocations(rc)
	}

	// Puerto compartido de avisos (Art. XII.4): el Notifier real de la spec 011
	// guarda el aviso y, si PUSH_ENABLED, encola el push que envía el worker.
	notifier, pushWorker, err := newNotifier(cfg, log, notificationsRepo, pushTokensRepo, userRepo)
	if err != nil {
		return err
	}

	// Baja de cuenta atómica (spec 021): una transacción de MongoDB y un eraser
	// por módulo (Art. XII), una línea cada uno. El orden importa: bookings
	// primero, porque cierra las solicitudes pendientes y desprende las fotos
	// antes de que otros módulos borren lo suyo.
	noticeSender, err := authnotices.New(notifier)
	if err != nil {
		return err
	}
	// Fotos de objetos y evidencias: el job «image» las destruye en Cloudinary
	// con reintento (spec 021, D-2); nunca queda en nil.
	imageDestroyer, err := newImageDestroyer(cfg)
	if err != nil {
		return err
	}
	deletionTx := adaptermongo.NewTxRunner(db)
	// Bitácora de auditoría inmutable (spec 020, Fase 2).
	auditGuard := newAuditGuard(db, deletionTx, log)
	deletion := accountDeletion{
		Audit: auditGuard,
		Tx:    deletionTx,
		Erasers: []authusecase.Eraser{
			bookingsmongo.NewEraser(db),
			itemsmongo.NewEraser(db),
			chatmongo.NewEraser(db),
			ratingsmongo.NewEraser(db),
			notificationsmongo.NewEraser(db),
			aimongo.NewEraser(db),
			assistantmongo.NewEraser(db),
			recomongo.NewEraser(db),
			incidentsmongo.NewEraser(db),
			reportsmongo.NewEraser(db),
			sanctionsmongo.NewEraser(db),
		},
		Jobs: deletionJobsRepo, Pending: userRepo, Images: imageDestroyer, Notices: noticeSender,
	}

	// Fachada de imágenes (spec 004) y puerto compartido de moderación (Art.
	// XII.4, filtro real de la spec 011, POL-16): se crean antes de auth porque
	// el perfil los usa (spec 025); todos los módulos reciben la misma instancia.
	imagesSvc, err := newImagesService(cfg, log)
	if err != nil {
		return err
	}
	var mod moderation.Checker = moderation.NewFilter()

	// Reservas reales (spec 007, RF-14): impiden dar de baja una cuenta (003)
	// o eliminar un objeto (005) con reservas aceptadas o en curso.
	authModule, authSvc, emailSvc, err := newAuthModule(cfg, log, userRepo, refreshRepo, emailRepo, limiter, bookingsmongo.NewUserActivity(db), revocations, deletion,
		profileDeps{Avatars: imagesSvc, Moderation: mod})
	if err != nil {
		return err
	}

	imagesModule, err := newImagesModule(cfg, log, authModule, limiter, imagesSvc)
	if err != nil {
		return err
	}

	itemsModule, itemsSvc, err := newItemsModule(log, authModule, userRepo, imagesSvc, mod, itemRepo, bookingsmongo.NewItemActivity(db))
	if err != nil {
		return err
	}

	searchModule, err := newSearchModule(log, authModule, db, imagesSvc)
	if err != nil {
		return err
	}

	// Chat de cada reserva (spec 008); su servicio es el chat.Opener real que
	// abre la conversación al crear una solicitud (reemplaza el vacío de 007).
	chatSvc, err := chatusecase.NewService(chatusecase.Deps{
		Conversations: convRepo, Messages: msgRepo, Sender: chatmongo.NewSender(db),
		Bookings: chatmongo.NewBookingReader(db), Accounts: chatmongo.NewAccountReader(db),
		Users: userRepo, Images: imagesSvc, Moderation: mod, Notifier: notifier, Log: log,
	})
	if err != nil {
		return err
	}
	chatModule, err := chathttp.NewModule(chathttp.ModuleDeps{
		Service: chatSvc, Authenticate: authModule.Authenticate(), Log: log,
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(),
	})
	if err != nil {
		return err
	}
	bookingsSvc, err := bookingsusecase.NewService(bookingsusecase.Deps{
		Repo: bookingRepo, Images: imagesSvc, Users: userRepo,
		Chat: chatSvc, Notifier: notifier, Log: log,
	})
	if err != nil {
		return err
	}
	bookingsModule, err := bookingshttp.NewModule(bookingshttp.ModuleDeps{
		Service:       bookingsSvc,
		Authenticate:  authModule.Authenticate(),
		RequireActive: authhttp.RequireActive(userRepo.ByID, nil),
		Log:           log,
	})
	if err != nil {
		return err
	}
	// Entrega y devolución (spec 009): evidencia, QR de un solo uso y cambio de
	// estado atómico. Responde con el mismo Booking que el módulo de reservas.
	// Las reglas de retraso viven en payments/domain y se inyectan aquí para que
	// el módulo de entrega no importe al de pagos.
	lateness, err := paymentsdomain.NewLateness()
	if err != nil {
		return err
	}
	handoverSvc, err := handoverusecase.NewService(handoverusecase.Deps{
		Repo: handovermongo.NewStageRepo(db), Bookings: bookingRepo,
		Images: imagesSvc, Notifier: notifier, Log: log, Lateness: lateness,
	})
	if err != nil {
		return err
	}
	handoverModule, err := handoverhttp.NewModule(handoverhttp.ModuleDeps{
		Service: handoverSvc, Authenticate: authModule.Authenticate(),
		WriteBooking: bookingsModule.WriteBooking, Log: log,
	})
	if err != nil {
		return err
	}
	// Pagos registrados y detección de retrasos (spec 009).
	paymentsSvc, err := paymentsusecase.NewService(paymentsusecase.Deps{
		Repo: paymentsRepo, Bookings: bookingRepo, Notifier: notifier, Log: log, Audit: auditGuard,
	})
	if err != nil {
		return err
	}
	paymentsModule, err := paymentshttp.NewModule(paymentshttp.ModuleDeps{
		Service: paymentsSvc, Authenticate: authModule.Authenticate(),
		WriteBooking: bookingsModule.WriteBooking, Log: log,
	})
	if err != nil {
		return err
	}
	// Calificaciones, incidencias y sanciones (spec 010). Las rutas de
	// administración exigen el rol admin además de la sesión (CA-05).
	// Rol también contra la base (AUD-017) y, con MFA_REQUIRED_FOR_ADMIN, sesión
	// con segundo factor (amr «otp», spec 019).
	requireAdmin := authhttp.RequireRole(authdomain.RoleAdmin, userRepo.ByID, log,
		authhttp.WithMFARequired(cfg.Auth.MFARequiredForAdmin))
	ratingsSvc, err := ratingsusecase.NewService(ratingsusecase.Deps{
		Repo: ratingsRepo, Bookings: bookingRepo, Users: userRepo, Notifier: notifier, Log: log,
	})
	if err != nil {
		return err
	}
	ratingsModule, err := ratingshttp.NewModule(ratingshttp.ModuleDeps{
		Service: ratingsSvc, Authenticate: authModule.Authenticate(), Log: log,
	})
	if err != nil {
		return err
	}
	incidentsSvc, err := incidentsusecase.NewService(incidentsusecase.Deps{
		Repo: incidentsRepo, Bookings: bookingRepo, Images: imagesSvc, Users: userRepo, Notifier: notifier, Log: log, Audit: auditGuard,
	})
	if err != nil {
		return err
	}
	incidentsModule, err := incidentshttp.NewModule(incidentshttp.ModuleDeps{
		Service: incidentsSvc, Authenticate: authModule.Authenticate(), RequireAdmin: requireAdmin, Log: log,
	})
	if err != nil {
		return err
	}
	sanctionsSvc, err := sanctionsusecase.NewService(sanctionsusecase.Deps{
		Repo: sanctionsRepo, Incidents: incidentsRepo, Directory: userRepo, Admin: userRepo, Notifier: notifier, Log: log, Audit: auditGuard,
	})
	if err != nil {
		return err
	}
	sanctionsModule, err := sanctionshttp.NewModule(sanctionshttp.ModuleDeps{
		Service: sanctionsSvc, Authenticate: authModule.Authenticate(), RequireAdmin: requireAdmin, Log: log,
	})
	if err != nil {
		return err
	}
	// Avisos y moderación (spec 011). Las rutas /admin/reports exigen el rol
	// admin además de la sesión (RF-10).
	notificationsSvc, err := notificationsusecase.NewService(notificationsusecase.Deps{Repo: notificationsRepo, Tokens: pushTokensRepo})
	if err != nil {
		return err
	}
	notificationsModule, err := notificationshttp.NewModule(notificationshttp.ModuleDeps{
		Service: notificationsSvc, Authenticate: authModule.Authenticate(), Log: log,
	})
	if err != nil {
		return err
	}
	reportsSvc, err := reportsusecase.NewService(reportsusecase.Deps{
		Repo: reportsRepo, Items: itemsSvc, Messages: chatmongo.NewMessageReader(db),
		Users: userRepo, Admin: userRepo, Notifier: notifier, Log: log, Audit: auditGuard,
	})
	if err != nil {
		return err
	}
	reportsModule, err := reportshttp.NewModule(reportshttp.ModuleDeps{
		Service: reportsSvc, Authenticate: authModule.Authenticate(), RequireAdmin: requireAdmin, Log: log,
	})
	if err != nil {
		return err
	}
	// IA: sugerencias al publicar (spec 014, parte A); apagada por defecto.
	suggestModule, err := newSuggestModule(cfg, log, authModule, limiter, imagesSvc, aiUsageRepo, mod)
	if err != nil {
		return err
	}
	// IA: asistente de proyectos (spec 014, parte B); apagado por defecto.
	assistantModule, err := newAssistantModule(cfg, log, authModule, limiter, aiCache, db, imagesSvc,
		aiUsageRepo, aiConversationsRepo, mod)
	if err != nil {
		return err
	}
	// ML: recomendaciones (spec 015); apagadas por defecto.
	recoModule, err := newRecoModule(cfg, log, authModule, limiter, db, imagesSvc, recoInteractionsRepo)
	if err != nil {
		return err
	}
	// Envío de push en segundo plano (spec 011, plan P-01); termina con ctx.
	pushDone := make(chan struct{})
	go func() {
		defer close(pushDone)
		if pushWorker != nil {
			pushWorker.Run(ctx)
		}
	}()
	// Vencimiento de solicitudes cada 60 s (plan 007 P-04); termina con ctx.
	expirerDone := make(chan struct{})
	go func() {
		jobs.RunExpirer(ctx, bookingsSvc, nil, log)
		close(expirerDone)
	}()
	// Bajas de cuenta pendientes cada 60 s (spec 021, N-1): jobs de la bandeja de
	// salida y marca deletionPending; termina con ctx.
	deletionDone := make(chan struct{})
	go func() {
		authjobs.RunDeletionWorker(ctx, authSvc, nil, log)
		close(deletionDone)
	}()
	emailDone := make(chan struct{})
	go func() {
		defer close(emailDone)
		if emailSvc != nil {
			authjobs.RunEmailWorker(ctx, emailSvc, nil, log)
		}
	}()
	// Devoluciones tardías cada 5 min (plan 009 P-05); termina con ctx.
	lateDone := make(chan struct{})
	go func() {
		paymentsjobs.RunLateDetector(ctx, paymentsSvc, nil, log)
		close(lateDone)
	}()

	mods := modules(moduleDeps{
		Log:           log,
		Notifier:      notifier,
		Moderation:    mod,
		Auth:          authModule,
		Images:        imagesModule,
		Items:         itemsModule,
		Search:        searchModule,
		Bookings:      bookingsModule,
		Chat:          chatModule,
		Handover:      handoverModule,
		Payments:      paymentsModule,
		Ratings:       ratingsModule,
		Incidents:     incidentsModule,
		Sanctions:     sanctionsModule,
		Notifications: notificationsModule,
		Reports:       reportsModule,
		Suggest:       suggestModule,
		Assistant:     assistantModule,
		Reco:          recoModule,
		Users:         userRepo,
	})
	for _, m := range mods {
		log.Info("módulo registrado", "module", m.Name())
	}

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: apihttp.NewRouter(apihttp.Deps{
			Log:             log,
			AllowedOrigins:  cfg.CORSAllowedOrigins,
			Pinger:          mc,
			Redis:           redisPinger,
			Limiter:         limiter,
			LimiterFallback: redis.NewMemoryLimiter(),
			RateLimit:       middleware.RateLimitConfig{Limit: cfg.Edge.GlobalRateLimitPerMin, Window: rateLimitWindow},
			Modules:         mods,
			Docs:            docsHandler(cfg.DocsEnabled),
			TrustedProxies:  cfg.Edge.TrustedProxies,
			Compress:        compressConfig(cfg.Edge.CompressionEnabled),
			SecurityHeaders: securityHeadersConfig(cfg),
			Meta: handler.MetaInfo{
				Name:        serviceName,
				Version:     resolveVersion(version, cfg.AppVersion),
				SemVer:      resolveSemver(semver, cfg.AppSemver),
				Environment: cfg.AppEnv,
				Features: handler.MetaFeatures{
					AISuggestions:    cfg.AI.SuggestionsEnabled,
					ProjectAssistant: cfg.AI.AssistantEnabled,
					Recommendations:  cfg.Reco.Enabled,
				},
			},
		}),
		ReadTimeout:       cfg.HTTPReadTimeout,
		ReadHeaderTimeout: cfg.HTTPReadTimeout,
		WriteTimeout:      cfg.HTTPWriteTimeout,
	}

	// HTTPS forzoso en staging y production (Art. XIV.4): config exige el
	// certificado allí, así que solo se sirve HTTP en desarrollo y pruebas.
	serve := srv.ListenAndServe
	scheme := "http"
	if cfg.TLS.Enabled() {
		if err := apihttp.ConfigureTLS(srv, cfg.TLS.CertFile, cfg.TLS.KeyFile); err != nil {
			return fmt.Errorf("no se pudo configurar HTTPS: %w", err)
		}
		serve = func() error { return srv.ListenAndServeTLS("", "") }
		scheme = "https"
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- serve() }()
	log.Info("servidor iniciado", "addr", cfg.HTTPAddr, "scheme", scheme, "env", cfg.AppEnv, "version", resolveVersion(version, cfg.AppVersion))

	select {
	case err := <-serveErr:
		return fmt.Errorf("el servidor se detuvo: %w", err)
	case <-ctx.Done():
	}

	log.Info("cerrando el servidor")
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("cierre del servidor: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("el servidor se detuvo: %w", err)
	}
	<-expirerDone // la tarea termina con ctx; se espera antes de cerrar MongoDB
	<-deletionDone
	<-emailDone
	<-lateDone
	<-pushDone
	log.Info("servidor detenido")
	return nil
}

// accountDeletion reúne lo que necesita la baja de cuenta atómica (spec 021).
type accountDeletion struct {
	Tx      authusecase.TxRunner
	Erasers []authusecase.Eraser
	Jobs    authusecase.Jobs
	Pending authusecase.PendingDeletions
	Images  authusecase.ImageDestroyer
	Notices authusecase.NoticeSender
	Audit   audit.Guard
}

// profileDeps son los puertos compartidos que usa el perfil (spec 025): la
// foto se verifica con images.Service y la biografía con la moderación.
type profileDeps struct {
	Avatars    imgport.Service
	Moderation moderation.Checker
}

// newAuthModule arma el módulo de la spec 003: argon2id, JWT, casos de uso y
// rutas, con el límite de register, login y refresh sobre el limitador común.
// Devuelve también los servicios que procesan bajas y correo en segundo plano.
func newAuthModule(cfg config.Config, log *slog.Logger, users *authmongo.UserRepo, refresh *authmongo.RefreshRepo, emailRepo *authmongo.EmailChallengeRepo, limiter ratelimit.Limiter, bookings authusecase.ActiveBookingChecker, revocations revocation.Store, deletion accountDeletion, profile profileDeps) (*authhttp.Module, *authusecase.Service, *authusecase.EmailService, error) {
	jwt, err := security.NewJWTWithKeys(cfg.Auth.JWTKeys(), cfg.Auth.AccessTTL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("no se pudo configurar JWT: %w", err)
	}
	// argon2id con presupuesto de memoria y espera acotada; el señuelo del
	// login se calcula aquí, al arrancar (P-01, A-07).
	hasher, err := security.NewHasher(security.DefaultMemoryBudgetKiB, security.DefaultMaxWait)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("no se pudo preparar argon2id: %w", err)
	}
	// Segundo factor TOTP (spec 019): sin MFA_ENCRYPTION_KEY (solo development y
	// test) las rutas /me/mfa responden 503 y el login sigue como siempre.
	var mfaStore authusecase.MFAStore
	var mfaCipher authusecase.SecretCipher
	if cfg.Auth.MFAEnabled() {
		c, err := security.NewMFACipher(cfg.Auth.MFAEncryptionKey.Reveal(), cfg.Auth.MFAEncryptionKeyPrevious.Reveal())
		if err != nil {
			return nil, nil, nil, fmt.Errorf("no se pudo configurar el cifrado de MFA: %w", err)
		}
		mfaStore, mfaCipher = users, c
	}
	// Correo transaccional (spec 023) antes que la cuenta: con la verificación
	// obligatoria (spec 026) el servicio de la cuenta lo usa para mandar el
	// enlace al registrarse y al intentar entrar sin verificar.
	var emailSvc *authusecase.EmailService
	var verifier authusecase.Verifier
	if cfg.SMTP.Enabled {
		emailSvc, err = newAuthEmailService(cfg.SMTP, authusecase.EmailDeps{
			Challenges: emailRepo, Accounts: users, Refresh: refresh, Hasher: hasher, Tx: deletion.Tx,
			LinkBaseURL: cfg.SMTP.LinkBaseURL,
		})
		if err != nil {
			return nil, nil, nil, err
		}
		verifier = emailSvc
	}
	svc, err := authusecase.NewService(authusecase.Deps{
		Users:                 users,
		Refresh:               refresh,
		Hasher:                hasher,
		Access:                jwt,
		NewRefresh:            security.NewRefreshToken,
		HashRefresh:           security.HashToken,
		RefreshTTL:            cfg.Auth.RefreshTTL,
		Bookings:              bookings,
		Revocations:           revocations,
		Events:                authhttp.SlogEvents{Log: log},
		Tx:                    deletion.Tx,
		Audit:                 deletion.Audit,
		Erasers:               deletion.Erasers,
		Jobs:                  deletion.Jobs,
		Pending:               deletion.Pending,
		Images:                deletion.Images,
		Notices:               deletion.Notices,
		EmailErasure:          authusecase.NewEmailErasure(emailRepo, cfg.SMTP.ChallengeSecret.Reveal()),
		MFA:                   mfaStore,
		Cipher:                mfaCipher,
		AdminMFARequired:      cfg.Auth.MFARequiredForAdmin,
		Limiter:               limiter,
		LimiterFallback:       redis.NewMemoryLimiter(),
		MFAAttemptsPerAccount: cfg.Auth.MFAAttemptsPerAccount,
		Avatars:               profile.Avatars,
		Moderation:            profile.Moderation,
		VerificationRequired:  cfg.SMTP.VerificationRequired,
		Verifier:              verifier,
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("no se pudo crear el servicio de auth: %w", err)
	}
	httpDeps := authhttp.ModuleDeps{
		Service:              svc,
		Tokens:               jwt,
		Log:                  log,
		Limiter:              limiter,
		LimiterFallback:      redis.NewMemoryLimiter(),
		LimitPerMinute:       cfg.Auth.RateLimitPerMin,
		AccountLoginLimit:    cfg.Auth.LoginAttemptsPerAccount,
		Revocations:          revocations,
		CredentialGeneration: users.CurrentCredentialGeneration,
		VerifiedAppURL:       cfg.SMTP.VerifiedAppURL,
	}
	if emailSvc != nil {
		httpDeps.Email = emailSvc
	}
	mod, err := authhttp.NewModule(httpDeps)
	if err != nil {
		return nil, nil, nil, err
	}
	return mod, svc, emailSvc, nil
}

func newAuthEmailService(cfg config.SMTP, deps authusecase.EmailDeps) (*authusecase.EmailService, error) {
	sender, err := authsmtp.New(authsmtp.Config{
		Host: cfg.Host, Port: cfg.Port, TLSMode: cfg.TLSMode, From: cfg.From,
		Username: cfg.Username.Reveal(), Password: cfg.Password.Reveal(), Timeout: cfg.Timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("no se pudo configurar el relay SMTP: %w", err)
	}
	deps.Sender, deps.Secret = sender, cfg.ChallengeSecret.Reveal()
	return authusecase.NewEmailService(deps)
}

// newImageDestroyer arma el borrado de fotos de la baja de cuenta (spec 021,
// D-2): la Admin API de Cloudinary detrás del puerto images/port.Destroyer.
func newImageDestroyer(cfg config.Config) (authusecase.ImageDestroyer, error) {
	d, err := images.NewDestroyer(images.Config{
		CloudName: cfg.Cloudinary.CloudName,
		APIKey:    cfg.Cloudinary.APIKey,
		APISecret: cfg.Cloudinary.APISecret.Reveal(),
	})
	if err != nil {
		return nil, fmt.Errorf("no se pudo configurar el borrado de imágenes: %w", err)
	}
	return authimages.New(d)
}

// newImagesService arma la fachada images.Service de la spec 004 (Cloudinary
// sin SDK) con la revisión de imágenes sensibles de la spec 025 (fase 2) si
// CONTENT_SAFETY_ENDPOINT está definida.
func newImagesService(cfg config.Config, log *slog.Logger) (imgport.Service, error) {
	icfg := images.Config{
		CloudName:  cfg.Cloudinary.CloudName,
		APIKey:     cfg.Cloudinary.APIKey,
		APISecret:  cfg.Cloudinary.APISecret.Reveal(),
		BaseFolder: cfg.Cloudinary.BaseFolder,
		MaxBytes:   cfg.Images.MaxBytes,
	}
	if cs := cfg.Images.ContentSafety; cs.Enabled() {
		icfg.ContentSafety = &images.ContentSafetyConfig{Endpoint: cs.Endpoint, Key: cs.Key.Reveal(), MinSeverity: cs.MinSeverity}
		log.Info("revisión de imágenes sensibles activa", "minSeverity", cs.MinSeverity)
	} else if cfg.AppEnv == config.EnvStaging || cfg.AppEnv == config.EnvProduction {
		log.Warn("revisión de imágenes sensibles apagada: falta CONTENT_SAFETY_ENDPOINT (spec 025, fase 2)")
	}
	svc, err := images.New(icfg)
	if err != nil {
		return nil, fmt.Errorf("no se pudo configurar Cloudinary: %w", err)
	}
	return svc, nil
}

// newImagesModule arma POST /uploads/signature (spec 004) protegido por auth.
func newImagesModule(cfg config.Config, log *slog.Logger, authModule *authhttp.Module, limiter ratelimit.Limiter, svc imgport.Service) (*imageshttp.Module, error) {
	return imageshttp.NewModule(imageshttp.ModuleDeps{
		Service:           svc,
		Authenticate:      authModule.Authenticate(),
		Log:               log,
		Limiter:           limiter,
		LimiterFallback:   redis.NewMemoryLimiter(),
		SignaturesPerHour: cfg.Images.SignaturesPerHour,
	})
}

// newItemsModule arma el módulo de la spec 005: casos de uso de objetos con
// images.Service, moderación (el filtro de la 011), perfiles públicos y
// RequireActive en POST /items (RF-12). bookings es el verificador real de
// la spec 007 (RF-14).
func newItemsModule(log *slog.Logger, authModule *authhttp.Module, userRepo *authmongo.UserRepo, imgs imgport.Service, mod moderation.Checker, repo *itemsmongo.ItemRepo, bookings itemsusecase.BookingChecker) (*itemshttp.Module, *itemsusecase.Service, error) {
	svc, err := itemsusecase.NewService(itemsusecase.Deps{
		Items:      repo,
		Images:     imgs,
		Moderation: mod,
		Users:      userRepo,
		Bookings:   bookings,
	})
	if err != nil {
		return nil, nil, err
	}
	// El servicio también es items.Moderation (spec 011): lo usan los reportes.
	module, err := itemshttp.NewModule(itemshttp.ModuleDeps{
		Service:       svc,
		Authenticate:  authModule.Authenticate(),
		RequireActive: authhttp.RequireActive(userRepo.ByID, nil),
		Log:           log,
	})
	return module, svc, err
}

// newSearchModule arma el módulo de la spec 006: búsqueda de solo lectura
// sobre items, users y bookings, con la miniatura de images.Service.
func newSearchModule(log *slog.Logger, authModule *authhttp.Module, db *mongo.Database, imgs imgport.Service) (*searchhttp.Module, error) {
	svc, err := searchusecase.NewService(searchusecase.Deps{
		Repo:   searchmongo.NewRepo(db, nil),
		Images: imgs,
	})
	if err != nil {
		return nil, err
	}
	return searchhttp.NewModule(searchhttp.ModuleDeps{
		Service:      svc,
		Authenticate: authModule.Authenticate(),
		Log:          log,
	})
}

// resolveVersion prefiere la versión inyectada por -ldflags; si el binario no
// la trae (sigue en "dev"), usa APP_VERSION de la configuración.
func resolveVersion(injected, fromEnv string) string {
	if injected != devVersion {
		return injected
	}
	return fromEnv
}

// semverPattern acepta X.Y.Z con prerrelease y metadatos opcionales (semver.org).
var semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// resolveSemver prefiere la versión semántica inyectada por -ldflags y, si no
// la hay, usa APP_SEMVER. Devuelve "" (campo omitido de /api/v1/meta) si
// ninguna es un semver válido.
func resolveSemver(injected, fromEnv string) string {
	for _, c := range []string{injected, fromEnv} {
		if semverPattern.MatchString(c) {
			return c
		}
	}
	return ""
}

// docsHandler devuelve Swagger UI si DOCS_ENABLED lo permite (development y
// staging); nil en otro caso, y el router no monta /docs.
func docsHandler(enabled bool) http.Handler {
	if !enabled {
		return nil
	}
	return docs.Handler()
}

// newNotifier arma el Notifier real de la spec 011 (RF-01, RF-05). Con
// cfg.Push.Enabled también crea el worker que envía los push a Expo en segundo
// plano (plan P-01, P-02); sin él devuelve nil y solo se guardan los avisos.
// El llamador ejecuta worker.Run con el contexto del servidor.
func newNotifier(cfg config.Config, log *slog.Logger, notifications *notificationsmongo.NotificationRepo, tokens *notificationsmongo.TokenRepo, users *authmongo.UserRepo) (notify.Notifier, *notificationsworker.Worker, error) {
	var pusher notify.Pusher
	var w *notificationsworker.Worker
	if cfg.Push.Enabled {
		var err error
		w, err = notificationsworker.New(notificationsworker.Deps{
			Tokens: tokens,
			Sender: notificationsexpo.NewClient(cfg.Push.URL, cfg.Push.AccessToken.Reveal(), 0),
			Log:    log,
		})
		if err != nil {
			return nil, nil, err
		}
		pusher = w
	}
	svc, err := notify.NewService(notify.ServiceDeps{Store: notifications, Users: users, Pusher: pusher, Log: log})
	if err != nil {
		return nil, nil, err
	}
	log.Info("avisos", "push_habilitado", cfg.Push.Enabled)
	return svc, w, nil
}

// newSuggestModule arma la parte A de la spec 014. Con AI_ENABLED=false no se
// crea el cliente del proveedor y la ruta responde service_unavailable
// (RF-06).
func newSuggestModule(cfg config.Config, log *slog.Logger, authModule *authhttp.Module, limiter ratelimit.Limiter,
	imgs imgport.Service, usage *aimongo.UsageRepo, mod moderation.Checker) (*suggesthttp.Module, error) {
	var gen suggestusecase.Describer
	if cfg.AI.SuggestionsEnabled {
		c, err := newAIProvider(cfg.AI.Suggest, aiopenai.Config{
			Timeout:          cfg.AI.SuggestTimeout,
			DisableReasoning: cfg.AI.SuggestReasoning == config.SuggestReasoningOff,
		})
		if err != nil {
			return nil, err
		}
		gen = c
	}
	loc, err := time.LoadLocation("America/Mexico_City")
	if err != nil {
		return nil, fmt.Errorf("zona horaria: %w", err)
	}
	svc := suggestusecase.New(suggestusecase.Config{
		Enabled: cfg.AI.SuggestionsEnabled, DailyLimit: cfg.AI.DailyLimit,
		BaseFolder: cfg.Cloudinary.BaseFolder, Location: loc, Timeout: cfg.AI.SuggestTimeout,
	}, suggestusecase.Deps{AI: gen, Images: imgs, Usage: usage, Moderation: mod})
	return suggesthttp.NewModule(suggesthttp.ModuleDeps{
		Service: svc, Authenticate: authModule.Authenticate(), Log: log,
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(), Location: loc,
	})
}

// newAssistantModule arma la parte B de la spec 014. Con ASSISTANT_ENABLED=false
// no se crea el cliente del proveedor y las rutas responden service_unavailable
// (RF-16). La búsqueda es la de la spec 006, con sus reglas de visibilidad.
func newAssistantModule(cfg config.Config, log *slog.Logger, authModule *authhttp.Module, limiter ratelimit.Limiter,
	aiCache cache.Cache, db *mongo.Database, imgs imgport.Service, usage *aimongo.UsageRepo,
	convs *assistantmongo.ConversationRepo, mod moderation.Checker) (*assistanthttp.Module, error) {
	var planner assistantusecase.Planner
	if cfg.AI.AssistantEnabled {
		c, err := newAIProvider(cfg.AI.Assistant(), aiopenai.Config{})
		if err != nil {
			return nil, err
		}
		planner = c
	}
	searchSvc, err := searchusecase.NewService(searchusecase.Deps{Repo: searchmongo.NewRepo(db, nil), Images: imgs})
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation("America/Mexico_City")
	if err != nil {
		return nil, fmt.Errorf("zona horaria: %w", err)
	}
	svc := assistantusecase.New(assistantusecase.Config{
		Enabled: cfg.AI.AssistantEnabled, DailyLimit: cfg.AI.AssistantDailyLimit, Location: loc,
	}, assistantusecase.Deps{
		AI: planner, Finder: assistantsearch.New(searchSvc, cfg.AI.AssistantRadiusKm),
		Conversations: convs, Usage: usage, Moderation: mod, Cache: aiCache,
	})
	return assistanthttp.NewModule(assistanthttp.ModuleDeps{
		Service: svc, Authenticate: authModule.Authenticate(), Log: log,
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(), Location: loc,
	})
}

// newRecoModule arma las recomendaciones de la spec 015. Con
// RECO_ENABLED=false las rutas responden service_unavailable (RF-10). Las
// tarjetas salen de la búsqueda de la spec 006, con sus reglas de visibilidad.
func newRecoModule(cfg config.Config, log *slog.Logger, authModule *authhttp.Module, limiter ratelimit.Limiter,
	db *mongo.Database, imgs imgport.Service, interactions *recomongo.InteractionRepo) (*recohttp.Module, error) {
	searchSvc, err := searchusecase.NewService(searchusecase.Deps{Repo: searchmongo.NewRepo(db, nil), Images: imgs})
	if err != nil {
		return nil, err
	}
	cards, err := recosearch.New(searchSvc)
	if err != nil {
		return nil, err
	}
	svc, err := recousecase.NewService(recousecase.Deps{
		Interactions: interactions, Requests: recomongo.NewRequestSource(db), Items: recomongo.NewItemSource(db),
		Model: recomongo.NewModelRepo(db), Meta: recomongo.NewMetaRepo(db), Cards: cards,
		Log: log, Enabled: cfg.Reco.Enabled,
	})
	if err != nil {
		return nil, err
	}
	log.Info("recomendaciones", "habilitadas", cfg.Reco.Enabled)
	return recohttp.NewModule(recohttp.ModuleDeps{
		Service: svc, Authenticate: authModule.Authenticate(), Log: log,
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(),
	})
}

// aiGenerator es el método que declaran como puerto los casos de uso de la
// spec 014 (suggest.Describer y assistant.Planner).
type aiGenerator interface {
	Generate(ctx context.Context, req aidomain.Request) ([]byte, error)
}

// newAIProvider crea el cliente de un proveedor (spec 014, RF-03, T016 y
// T017): openai (Groq, OpenRouter u otro compatible) y ollama (local) usan el
// adaptador compatible con OpenAI; gemini, el suyo. Cada parte tiene su
// proveedor (AI_* para el asistente, SUGGEST_* para las sugerencias). opts trae
// las opciones propias de la parte (tiempo y razonamiento; T018) y solo las
// usa el adaptador compatible con OpenAI.
func newAIProvider(p config.Provider, opts aiopenai.Config) (aiGenerator, error) {
	if p.Name == config.AIProviderGemini {
		return gemini.New(gemini.Config{BaseURL: p.BaseURL, Model: p.Model, APIKey: p.APIKey.Reveal()})
	}
	opts.BaseURL, opts.Model, opts.APIKey = p.BaseURL, p.Model, p.APIKey.Reveal()
	return aiopenai.New(opts)
}

// compressConfig devuelve la configuración de gzip si está activada
// (HTTP_COMPRESSION_ENABLED, true por omisión; spec 018, C-08).
func compressConfig(enabled bool) *middleware.CompressConfig {
	if !enabled {
		return nil
	}
	c := middleware.DefaultCompressConfig()
	return &c
}

// securityHeadersConfig activa HSTS en staging y producción cuando la API
// sirve TLS (spec 018, C-01). La vigencia sale de HSTS_MAX_AGE (por omisión
// 1 año en producción, con includeSubDomains, y 1 día en staging; cero la
// desactiva). Sin TLS o en development y test no se envía nunca.
func securityHeadersConfig(cfg config.Config) middleware.SecurityHeadersConfig {
	if !cfg.TLS.Enabled() || (cfg.AppEnv != config.EnvStaging && cfg.AppEnv != config.EnvProduction) {
		return middleware.SecurityHeadersConfig{}
	}
	return middleware.SecurityHeadersConfig{
		HSTSMaxAge:            cfg.Edge.HSTSMaxAge,
		HSTSIncludeSubDomains: cfg.Edge.HSTSIncludeSubDomains,
	}
}
