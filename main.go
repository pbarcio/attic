// Attic: your files, pages and share links on a server you run.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/pbarcio/attic/internal/app"
)

//go:embed web
var web embed.FS

func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" { // for Docker: is the one that is running all right?
		c := http.Client{Timeout: 4 * time.Second}
		r, err := c.Get("http://127.0.0.1:" + port() + "/api/health")
		if err != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "cage" { // Attic calls itself with this, for the program that makes small pictures
		log.Fatal(app.Cage(os.Args[2], os.Args[3], os.Args[4:]))
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(96 << 20) // collects garbage more eagerly from here on; not a hard limit
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if err := app.Rights(); err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 2 && os.Args[1] == "restore" { // a new server, and only the backup is left
		if err := app.Restore(env("FILES_DIR", "/files"), env("DATA_DIR", "/data"), env("BACKUP_DIR", "/backup"), port(), os.Stdin, os.Stdout); err != nil {
			fmt.Println("\n" + err.Error())
			os.Exit(1)
		}
		return
	}
	cfg, err := app.FromEnv()
	if err != nil {
		log.Fatal(err)
	}
	pages, _ := fs.Sub(web, "web")
	a, err := app.New(cfg, pages)
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	if len(os.Args) > 2 && os.Args[1] == "recovery" { // for somebody who can't get in any more: attic recovery sam
		code, err := a.NewRecovery(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("Sign in with this code. It works once:\n\n       ", code)
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "owner" { // for a setup by script, before the first start
		if err := a.NewOwner(os.Args[2], os.Args[3]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 {
		log.Fatal("attic, attic health, attic restore, attic recovery <name of the folder>, or attic owner <name> <id at the sign-in service>")
	}
	stop := make(chan struct{})
	go a.Work(stop)
	go a.Read(stop)
	go a.ReadFiles(stop)
	srv := &http.Server{Addr: ":" + cfg.Port, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	small := &http.Server{Addr: ":" + cfg.SharePort, Handler: a.ShareHandler(), ReadHeaderTimeout: srv.ReadHeaderTimeout, IdleTimeout: srv.IdleTimeout, MaxHeaderBytes: srv.MaxHeaderBytes}
	srv.RegisterOnShutdown(a.Hush)
	if cfg.SharePort != "" {
		go func() {
			log.Printf("Port %s knows nothing but share links", cfg.SharePort)
			if err := small.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
	}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		close(stop)
		ctx, end := context.WithTimeout(context.Background(), 8*time.Second)
		defer end()
		small.Shutdown(ctx)
		srv.Shutdown(ctx)
	}()
	log.Printf("Attic %s: %s, port %s", app.Version, a.Where(), cfg.Port)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
}

func port() string { return env("PORT", "8080") }

func env(name, otherwise string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return otherwise
}
