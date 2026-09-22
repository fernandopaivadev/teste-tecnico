package app

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"seatreservation/internal/config"
	"seatreservation/internal/renderer"
	"seatreservation/internal/services"
)

type App struct {
	server *http.Server
	router *Router
	ctx    context.Context
	cancel context.CancelFunc
}

func getBasePath() string {
	dir, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	return dir
}

// NewHandler builds the full middleware chain over the routed app.
func NewHandler() http.Handler {
	router := NewRouter()
	registerRoutes(router, NewAPIController(renderer.NewTemplateRenderer()))

	basePath := getBasePath()
	return Chain(
		router,
		RecoveryMiddleware(),
		SecurityMiddleware(),
		LogMiddleware(),
		StaticMiddleware(filepath.Join(basePath, "web/static"), "/static"),
	)
}

func NewApp() *App {
	ctx, cancel := context.WithCancel(context.Background())
	router := NewRouter()
	registerRoutes(router, NewAPIController(renderer.NewTemplateRenderer()))

	handler := Chain(
		router,
		RecoveryMiddleware(),
		SecurityMiddleware(),
		LogMiddleware(),
		StaticMiddleware(filepath.Join(getBasePath(), "web/static"), "/static"),
	)

	server := &http.Server{
		Addr:         ":" + config.ConfigVars.HTTPServerPort,
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	a := &App{server: server, router: router, ctx: ctx, cancel: cancel}

	// Start the background expiry loop.
	go runExpiryLoop(ctx, config.ConfigVars.ExpiryInterval)

	return a
}

// runExpiryLoop sweeps expired reservations at the given interval.
func runExpiryLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			services.ExpireReservations()
		}
	}
}

func registerRoutes(router *Router, api *APIController) {
	router.GET("/", api.Index)
	router.GET("/reserva/:code", api.ReservationPage)

	router.GET("/api/travels/:id/seats", api.ListSeats)
	router.POST("/api/reservations", api.CreateReservation)
	router.GET("/api/reservations/:code", api.GetReservation)
	router.POST("/webhooks/pagamento", api.PaymentWebhook)
}

func (a *App) Start() error {
	log.Printf("[http] server starting on :%s", config.ConfigVars.HTTPServerPort)
	return a.server.ListenAndServe()
}

func (a *App) Shutdown() error {
	if a.cancel != nil {
		a.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return a.server.Shutdown(ctx)
}