package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // o fuso funciona mesmo em contêiner mínimo e no Windows

	"agendamento/internal/api"
	"agendamento/internal/store"
	"agendamento/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("servidor encerrado", "erro", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadEnv(".env"); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	loc, err := time.LoadLocation(env("TIME_ZONE", "America/Sao_Paulo"))
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, env("DATABASE_URL", "postgres://agenda:agenda@127.0.0.1:5433/agenda"))
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	demo := env("DEMO_MODE", "false") == "true"
	if demo {
		if err := st.PrepareDemo(ctx); err != nil {
			return err
		}
		if _, err := st.ResetDemo(ctx, time.Now().In(loc)); err != nil {
			return err
		}
		go renewDemo(ctx, st, loc)
	}
	password := env("ADMIN_PASSWORD", "")
	if password == "" {
		password = rand.Text()
		slog.Warn("ADMIN_PASSWORD não definida; senha provisória gerada", "senha", password)
	}

	hub := api.NewHub(2000)
	go listen(ctx, st, hub)

	srv := &http.Server{
		Addr: listenAddr(),
		Handler: api.New(api.Config{
			Studio: env("STUDIO_NAME", "Estúdio Prumo"), AdminPassword: password, Location: loc,
			BehindProxy: env("BEHIND_PROXY", "false") == "true", ClientIPHeader: env("CLIENT_IP_HEADER", ""), Now: time.Now, BookingLimit: 10, Demo: demo,
		}, st, hub, web.Files()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       time.Minute,
		// Sem WriteTimeout: ele derrubaria as conexões de /api/events.
	}
	srv.RegisterOnShutdown(hub.Close)

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("servidor no ar", "endereco", "http://"+srv.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("encerrando")
	timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(timeout)
}

// listen repassa os avisos do banco para o hub e reconecta se a conexão cair.
func listen(ctx context.Context, st *store.Store, hub *api.Hub) {
	for ctx.Err() == nil {
		// Ao (re)conectar, derruba os clientes para que busquem o que perderam.
		err := st.Listen(ctx, hub.DropAll, hub.Publish)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("escuta do banco interrompida", "erro", err)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// renewDemo confere a cada minuto se o dia virou. É mais simples e resistente
// do que agendar para a meia-noite: sobrevive a falhas e a pausas da máquina.
func renewDemo(ctx context.Context, st *store.Store, loc *time.Location) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		switch done, err := st.ResetDemo(ctx, time.Now().In(loc)); {
		case err != nil && ctx.Err() == nil:
			slog.Error("falha ao renovar a demonstração", "erro", err)
		case done:
			slog.Info("demonstração renovada")
		}
	}
}

// listenAddr dá prioridade a PORT, que serviços gerenciados definem sozinhos.
func listenAddr() string {
	if port := os.Getenv("PORT"); port != "" {
		return "0.0.0.0:" + port
	}
	return env("ADDR", "127.0.0.1:8090")
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadEnv lê linhas CHAVE=valor. Variáveis já definidas no sistema têm prioridade.
func loadEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		if _, set := os.LookupEnv(key); !set {
			os.Setenv(key, value)
		}
	}
	return sc.Err()
}
