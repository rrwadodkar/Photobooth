package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/handler"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/scanner"
	"photobooth-api/internal/service"
	"photobooth-api/pkg/storage"

	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
)

func main() {
	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 1. Initialize database connection
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		log.Fatal("DB_URL env var is required")
	}
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("Failed to ping database: %v", err)
	}

	repo := repository.NewPostgresRepository(db)

	// 1b. Initialize filesystem storage for photos (base path from env).
	storagePath := os.Getenv("STORAGE_PATH")
	if storagePath == "" {
		storagePath = "/data/storage"
	}
	fileStore, err := storage.NewFileSystemManager(storagePath)
	if err != nil {
		log.Fatalf("Failed to initialize file storage: %v", err)
	}
	if cachePath := os.Getenv("CACHE_PATH"); cachePath != "" {
		fileStore.CachePath = cachePath
	}

	// 1c. Read-only library mount: paths under LIBRARY_DIR are served and
	// auto-tagged in place (referenced, never copied) from the host photo folder.
	libraryRoot := os.Getenv("LIBRARY_DIR")
	if libraryRoot != "" {
		if abs, err := filepath.Abs(libraryRoot); err == nil {
			libraryRoot = abs
		}
		fileStore.LibraryRoot = libraryRoot
	}

	// 2. Initialize AI client (Redis-backed producer for the ai-worker)
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "redis:6379"
	}
	aiClient := ai.NewClient(redisAddr)

	// 3. Initialize Services
	authService := service.NewAuthService(repo)
	albumService := service.NewAlbumService(repo)
	tagService := service.NewPhotoTagService(aiClient, repo, fileStore)
	photoService := service.NewPhotoService(repo, fileStore, tagService)
	personService := service.NewPersonService(repo)

	// 3b. Face service & memory video service need the AI client.
	faceService := service.NewFaceService(repo, aiClient, fileStore, tagService)
	memoryService := service.NewMemoryService(repo, aiClient, fileStore)

	// 3c. Library scanner (scan-in-place): disabled unless LIBRARY_DIR is set.
	var sc *scanner.Scanner
	if libraryRoot != "" {
		scanCfg := scanner.Config{
			LibraryRoot:       libraryRoot,
			StorageRoot:       storagePath,
			IsStorageInFlight: fileStore.IsInFlight,
			Interval:          parseDurationEnv("SCAN_INTERVAL", 60*time.Second),
			WatchInterval: parseDurationEnv("WATCH_INTERVAL", 4*time.Second),
			Username:      os.Getenv("INGEST_USER"),
			Password:      os.Getenv("INGEST_PASSWORD"),
			Album:         os.Getenv("INGEST_ALBUM"),
		}
		sc = scanner.New(repo, faceService, tagService, scanCfg)
		go func() {
			log.Printf("Library scanner started: root=%s interval=%s user=%q album=%q",
				libraryRoot, scanCfg.Interval, scanCfg.Username, scanCfg.Album)
			sc.Run(rootCtx)
		}()
	}

	// 3d. Continuous background enricher (face detection, face auto-mapping, AI tags, spam sweep).
	spamService := service.NewSpamService(repo)
	enricher := service.NewBackgroundEnricher(repo, faceService, tagService, service.EnricherConfig{})
	enricher.SetSpamService(spamService)
	go enricher.Run(rootCtx)

	// 3e. Background trash purge (items older than 30 days, checked every 6h).
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-rootCtx.Done():
				return
			case <-ticker.C:
				if n, err := photoService.PurgeExpiredTrash(rootCtx, 30*24*time.Hour); err != nil {
					log.Printf("[trash-purge] error: %v", err)
				} else if n > 0 {
					log.Printf("[trash-purge] removed %d expired trashed photo(s)", n)
				}
			}
		}
	}()

	// 4. Initialize Handlers
	vaultClient, err := service.NewVaultClient(rootCtx)
	if err != nil {
		log.Printf("Warning: failed to initialize Vault client: %v", err)
	}
	h := handler.NewHandler(authService, albumService, vaultClient, aiClient, photoService, fileStore, personService, tagService, faceService, tagService, sc)
	h.MemoryService = memoryService
	h.FamilyService = service.NewFamilyService(repo)
	h.SpamService = spamService
	h.OrganizeService = service.NewOrganizeService(repo, fileStore, photoService)
	if mb, err := strconv.ParseInt(os.Getenv("MAX_UPLOAD_MB"), 10, 64); err == nil && mb > 0 {
		h.MaxUploadBytes = mb << 20
	}
	h.ReadyCheck = func(ctx context.Context) error {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := db.PingContext(c); err != nil {
			return fmt.Errorf("db: %w", err)
		}
		if err := aiClient.Ping(c); err != nil {
			return fmt.Errorf("redis: %w", err)
		}
		return nil
	}

	// 5. Setup Router & Middleware
	router := mux.NewRouter()
	router.Use(handler.SecurityAndCORSMiddleware)

	authLimiter := handler.NewRateLimiter(30, time.Minute)
	shareLimiter := handler.NewRateLimiter(120, time.Minute)

	// --- Health & Readiness ---
	router.HandleFunc("/healthz", h.HealthzHandler).Methods("GET")
	router.HandleFunc("/readyz", h.ReadyzHandler).Methods("GET")

	// --- Public Auth Routes (Rate-limited) ---
	authPublic := router.PathPrefix("/api/v1/auth").Subrouter()
	authPublic.Use(authLimiter.Middleware)
	authPublic.HandleFunc("/register", h.RegisterHandler).Methods("POST", "OPTIONS")
	authPublic.HandleFunc("/login", h.LoginHandler).Methods("POST", "OPTIONS")

	// --- Protected Routes (Requires Full Session JWT Middleware) ---
	authMiddleware := handler.JWTAuthMiddleware(h)

	v1 := router.PathPrefix("/api/v1").Subrouter()
	v1.Use(authMiddleware)

	v1.HandleFunc("/auth/media-token", h.MediaTokenHandler).Methods("GET")
	v1.HandleFunc("/auth/logout", h.LogoutHandler).Methods("POST")

	v1.HandleFunc("/albums", h.GetAlbumsHandler).Methods("GET")
	v1.HandleFunc("/albums", h.CreateAlbumHandler).Methods("POST")
	v1.HandleFunc("/albums/spam", h.GetSpamAlbumHandler).Methods("GET")
	v1.HandleFunc("/albums/spam/scan", h.ScanSpamAlbumHandler).Methods("POST")
	v1.HandleFunc("/albums/spam/not-spam", h.MarkNotSpamHandler).Methods("POST")
	v1.HandleFunc("/albums/spam/trash", h.MoveSpamToTrashHandler).Methods("POST")
	v1.HandleFunc("/albums/organize/preview", h.PreviewOrganizeHandler).Methods("POST")
	v1.HandleFunc("/albums/organize", h.RunOrganizeHandler).Methods("POST")
	v1.HandleFunc("/trips", h.ListTripsHandler).Methods("GET")
	v1.HandleFunc("/trips/preview", h.PreviewTripHandler).Methods("POST")
	v1.HandleFunc("/trips", h.CreateTripHandler).Methods("POST")
	v1.HandleFunc("/trips/{id}/sync", h.SyncTripHandler).Methods("POST")
	v1.HandleFunc("/trips/{id}", h.DeleteTripHandler).Methods("DELETE")
	v1.HandleFunc("/albums/{id}", h.UpdateAlbumHandler).Methods("PUT")
	v1.HandleFunc("/albums/{id}", h.DeleteAlbumHandler).Methods("DELETE")
	v1.HandleFunc("/albums/{id}/share", h.CreateAlbumShareHandler).Methods("POST")
	v1.HandleFunc("/albums/{id}/share", h.RevokeAlbumShareHandler).Methods("DELETE")
	v1.HandleFunc("/scan", h.ScanHandler).Methods("POST")
	v1.HandleFunc("/scan/status", h.GetScanStatusHandler).Methods("GET")

	// Photo/video upload (single streaming POST + resumable chunked upload sessions) + list.
	v1.HandleFunc("/albums/{id}/photos", h.UploadPhotoHandler).Methods("POST")
	v1.HandleFunc("/albums/{id}/photos", h.ListPhotosHandler).Methods("GET")
	v1.HandleFunc("/uploads/sessions", h.CreateUploadSessionHandler).Methods("POST")
	v1.HandleFunc("/uploads/sessions/{id}", h.GetUploadSessionHandler).Methods("GET")
	v1.HandleFunc("/uploads/sessions/{id}", h.AppendUploadChunkHandler).Methods("PATCH", "PUT")
	v1.HandleFunc("/uploads/sessions/{id}/complete", h.CompleteUploadSessionHandler).Methods("POST")
	v1.HandleFunc("/uploads/sessions/{id}", h.AbortUploadSessionHandler).Methods("DELETE")

	// People directory, clustering, merge, + tagging.
	v1.HandleFunc("/people", h.ListPeopleHandler).Methods("GET")
	v1.HandleFunc("/people", h.CreatePersonHandler).Methods("POST")
	v1.HandleFunc("/people/merge", h.MergePeopleHandler).Methods("POST")
	v1.HandleFunc("/people/match", h.MatchUnidentifiedFacesHandler).Methods("POST")
	v1.HandleFunc("/people/clusters", h.ClusterFacesHandler).Methods("GET")
	v1.HandleFunc("/people/clusters/assign", h.AssignFaceClusterHandler).Methods("POST")
	v1.HandleFunc("/people/{id}", h.RenamePersonHandler).Methods("PATCH")
	v1.HandleFunc("/people/{id}", h.DeletePersonHandler).Methods("DELETE")
	v1.HandleFunc("/people/{id}/photos", h.PhotosByPersonHandler).Methods("GET")
	// Known-faces import: enroll reference faces from uploaded images + backfill.
	v1.HandleFunc("/people/{id}/enroll", h.EnrollFacesHandler).Methods("POST")

	// Families grouping people together.
	v1.HandleFunc("/families", h.ListFamiliesHandler).Methods("GET")
	v1.HandleFunc("/families", h.CreateFamilyHandler).Methods("POST")
	v1.HandleFunc("/families/{id}", h.GetFamilyHandler).Methods("GET")
	v1.HandleFunc("/families/{id}", h.DeleteFamilyHandler).Methods("DELETE")
	v1.HandleFunc("/families/{id}/photos", h.ListFamilyPhotosHandler).Methods("GET")
	v1.HandleFunc("/families/{id}/members", h.AddFamilyMemberHandler).Methods("POST")
	v1.HandleFunc("/families/{id}/members/{personID}", h.RemoveFamilyMemberHandler).Methods("DELETE")

	// Family groups combining multiple families together.
	v1.HandleFunc("/family-groups", h.ListFamilyGroupsHandler).Methods("GET")
	v1.HandleFunc("/family-groups", h.CreateFamilyGroupHandler).Methods("POST")
	v1.HandleFunc("/family-groups/{id}", h.GetFamilyGroupHandler).Methods("GET")
	v1.HandleFunc("/family-groups/{id}", h.DeleteFamilyGroupHandler).Methods("DELETE")
	v1.HandleFunc("/family-groups/{id}/photos", h.ListFamilyGroupPhotosHandler).Methods("GET")
	v1.HandleFunc("/family-groups/{id}/families", h.AddFamilyToGroupHandler).Methods("POST")
	v1.HandleFunc("/family-groups/{id}/families/{familyID}", h.RemoveFamilyFromGroupHandler).Methods("DELETE")

	// Search + batch + trash + favorites + metadata backfill (literal paths before /{id}).
	v1.HandleFunc("/search", h.SearchPhotosHandler).Methods("GET")
	v1.HandleFunc("/photos/backfill", h.BackfillHandler).Methods("POST")
	v1.HandleFunc("/photos/metadata/backfill", h.BackfillMetadataHandler).Methods("POST")
	v1.HandleFunc("/photos/duplicates/scan", h.ScanDuplicatesHandler).Methods("POST")
	v1.HandleFunc("/photos/duplicates/trash", h.TrashDuplicatesHandler).Methods("POST")
	v1.HandleFunc("/photos/trash", h.ListTrashHandler).Methods("GET")
	v1.HandleFunc("/photos/trash", h.EmptyTrashHandler).Methods("DELETE")
	v1.HandleFunc("/photos/batch", h.BatchPhotosHandler).Methods("POST")
	v1.HandleFunc("/photos/download", h.DownloadPhotosZipHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}/favorite", h.ToggleFavoriteHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}/restore", h.RestorePhotoHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}/metadata/retry", h.RetryPhotoMetadataHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}/edited", h.SaveEditedPhotoHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}", h.EditPhotoMetadataHandler).Methods("PATCH")
	v1.HandleFunc("/photos/{id}", h.DeletePhotoHandler).Methods("DELETE")
	v1.HandleFunc("/photos", h.ListAllPhotosHandler).Methods("GET")
	v1.HandleFunc("/photos/{id}/tags", h.ListTagsForPhotoHandler).Methods("GET")
	v1.HandleFunc("/photos/{id}/tags", h.AddTagHandler).Methods("POST")
	v1.HandleFunc("/tags/{id}", h.DeleteTagHandler).Methods("DELETE")

	// Automatic face detection + one-click assign.
	v1.HandleFunc("/photos/{id}/autotag", h.AutotagPhotoHandler).Methods("POST")
	v1.HandleFunc("/photos/{id}/detected-faces", h.ListDetectedFacesHandler).Methods("GET")
	v1.HandleFunc("/photos/{id}/detected-faces/{faceID}/assign", h.AssignDetectedFaceHandler).Methods("POST")

	// AI analysis & inference settings endpoints
	v1.HandleFunc("/analyze", h.AnalyzeHandler).Methods("POST")
	v1.HandleFunc("/analyze/{id}", h.GetAnalyzeHandler).Methods("GET")
	v1.HandleFunc("/settings/ai", h.GetAISettingsHandler).Methods("GET")
	v1.HandleFunc("/settings/ai", h.UpdateAISettingsHandler).Methods("PUT")
	v1.HandleFunc("/settings/ai/test", h.TestAISettingsHandler).Methods("POST")
	v1.HandleFunc("/settings/library", h.GetLibrarySettingsHandler).Methods("GET")
	v1.HandleFunc("/settings/library", h.UpdateLibrarySettingsHandler).Methods("PUT")

	// Memory highlight videos
	v1.HandleFunc("/memories/suggestions", h.ListMemorySuggestionsHandler).Methods("GET")
	v1.HandleFunc("/memories/auto", h.AutoGenerateMemoriesHandler).Methods("POST")
	v1.HandleFunc("/memories", h.ListMemoriesHandler).Methods("GET")
	v1.HandleFunc("/memories", h.CreateMemoryHandler).Methods("POST")
	v1.HandleFunc("/memories/{id}", h.DeleteMemoryHandler).Methods("DELETE")

	// Public share link endpoints (rate-limited, read-only).
	sharePublic := router.PathPrefix("/api/v1/share").Subrouter()
	sharePublic.Use(shareLimiter.Middleware)
	sharePublic.HandleFunc("/{token}", h.GetSharedAlbumHandler).Methods("GET")
	sharePublic.HandleFunc("/{token}/photos/{photoID}", h.GetSharedPhotoHandler).Methods("GET")

	// Media serving endpoints (accept full JWT or media-scoped ?token=).
	router.HandleFunc("/api/v1/photos/{id}", h.GetPhotoHandler).Methods("GET")
	router.HandleFunc("/api/v1/people/{id}/avatar", h.PersonAvatarHandler).Methods("GET")
	router.HandleFunc("/api/v1/faces/{id}/crop", h.DetectedFaceCropHandler).Methods("GET")
	router.HandleFunc("/api/v1/memories/{id}/video", h.StreamMemoryVideoHandler).Methods("GET")

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Starting Photobooth API Server on :8080")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("API server error: %v", err)
		}
	}()

	<-rootCtx.Done()
	log.Println("Shutting down API server gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown error: %v", err)
	}
}

// parseDurationEnv reads a Go duration from env, falling back to def when unset
// or invalid (so a bad value never prevents startup).
func parseDurationEnv(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		log.Printf("Warning: invalid %s=%q, using %s", key, v, def)
	}
	return def
}
