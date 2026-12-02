package main

import (
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/controllers"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/routes"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
)

// shutdownCh is closed on SIGTERM/SIGINT so background goroutines can exit cleanly.
var (
	shutdownCh                  = make(chan struct{})
	sweepTickerDuration         = 15 * time.Minute
	snapshotCheckTickerDuration = 15 * time.Minute
	connectDBFn                 = db.Connect
	startWatcherFn      = utils.Watcher
	startAIMonitorFn    = utils.StartAIMonitor
	listenAppFn         = func(app *fiber.App, addr string) error { return app.Listen(addr) }
	fatalLogFn          = log.Fatal
)

func startBackgroundSweep(stopCh <-chan struct{}, interval time.Duration) {
	controllers.SweepOverdueInvoices()
	_, _, _ = controllers.RunDueRecurringTemplates(db.DB, time.Now().UTC())
	utils.RunReconciliation()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			controllers.SweepOverdueInvoices()
			_, _, _ = controllers.RunDueRecurringTemplates(db.DB, time.Now().UTC())
			utils.RunReconciliation()
		case <-stopCh:
			return
		}
	}
}

func startSnapshotScheduler(stopCh <-chan struct{}, interval time.Duration) {
	controllers.RunScheduledSnapshotIfDue()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			controllers.RunScheduledSnapshotIfDue()
		case <-stopCh:
			return
		}
	}
}

func initDropboxLocation() {
	var dropboxSetting models.AppSetting
	if db.DB != nil {
		if err := db.DB.Where("key = ?", "DocumentDropboxPath").First(&dropboxSetting).Error; err == nil && dropboxSetting.Value != "" {
			if _, err := constants.SetDropboxLocation(dropboxSetting.Value); err != nil {
				log.Printf("Warning: saved DocumentDropboxPath (%s) could not be loaded: %v", dropboxSetting.Value, err)
			}
			return
		}
	}
	if envPath := os.Getenv("DOCUMENT_DATA_PATH"); envPath != "" {
		if _, err := constants.SetDropboxLocation(envPath); err != nil {
			log.Printf("Warning: env DOCUMENT_DATA_PATH (%s) could not be loaded: %v", envPath, err)
		}
	}
}

func resolveProcessedImagePath(baseDir, relPath string) (string, bool) {
	cleanedBase := filepath.Clean(baseDir)
	cleanTarget := filepath.Clean(filepath.Join(cleanedBase, relPath))
	if !strings.HasPrefix(cleanTarget, cleanedBase+string(filepath.Separator)) && cleanTarget != cleanedBase {
		return "", false
	}
	return cleanTarget, true
}

func newApp() *fiber.App {
	app := fiber.New(fiber.Config{
		BodyLimit: 50 << 20, // 50 MB — max image + bank statement upload size
	})

	app.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"http://localhost:5173"},
		AllowHeaders:     []string{"Origin, Content-Type, Accept, Authorization"},
		AllowCredentials: true,
	}))

	routes.SetupRoutes(app)

	// Expose the processed/ folder so the frontend can display receipt images dynamically
	app.Get("/api/images/*", func(c fiber.Ctx) error {
		cleanTarget, ok := resolveProcessedImagePath(constants.GetProcessedPath(), c.Params("*"))
		if !ok {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Access denied"})
		}
		c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Set("Pragma", "no-cache")
		c.Set("Expires", "0")
		return c.SendFile(cleanTarget)
	})

	return app
}

func main() {
	connectDBFn()

	// 15-minute background reconciliation & overdue sweep ticker
	go startBackgroundSweep(shutdownCh, sweepTickerDuration)

	// Periodic database snapshot scheduler
	go startSnapshotScheduler(shutdownCh, snapshotCheckTickerDuration)

	// Initialize dynamic dropbox location from DB settings or environment
	initDropboxLocation()

	if err := utils.CreateDirsIfNotExists(); err != nil {
		fatalLogFn("Failed to create watched \"inbox/\" and \"processed/\" folders:", err)
		return
	}

	// Track local AI readiness + model download progress. Must start before the inbox is
	// scanned so receipts already waiting there are queued instead of sent to a cold AI.
	startAIMonitorFn(shutdownCh)

	if err := startWatcherFn(); err != nil {
		fatalLogFn("Failed to start the watcher:", err)
		return
	}

	app := newApp()

	// Graceful shutdown on SIGTERM/SIGINT
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sigCh
		log.Println("Shutting down server...")
		select {
		case <-shutdownCh:
		default:
			close(shutdownCh) // signal background goroutines to exit
		}
		_ = app.Shutdown()
	}()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	if err := listenAppFn(app, ":"+port); err != nil {
		fatalLogFn(err)
	}
}
