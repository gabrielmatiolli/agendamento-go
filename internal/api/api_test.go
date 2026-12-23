package api_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	_ "time/tzdata"

	"agendamento/internal/agenda"
	"agendamento/internal/api"
	"agendamento/internal/store"

	"github.com/jackc/pgx/v5"
)

const password = "senha-de-teste"

type env struct {
	*httptest.Server
	store *store.Store
	loc   *time.Location
	day   time.Time // segunda-feira, dois dias depois do "agora" do teste
	dbURL string
}

// setup cria um schema só para o teste e o apaga no fim.
func setup(t *testing.T, bookingLimit int, options ...func(*api.Config)) env {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("defina TEST_DATABASE_URL para rodar os testes com banco")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	schema := "teste_" + strings.ToLower(rand.Text())
	// A extensão fica em public para ser compartilhada pelos testes paralelos.
	for _, sql := range []string{
		"SELECT pg_advisory_lock(99)",
		"CREATE EXTENSION IF NOT EXISTS btree_gist SCHEMA public",
		"SELECT pg_advisory_unlock(99)",
		"CREATE SCHEMA " + schema,
	} {
		if _, err := admin.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close(ctx)
	})

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	dbURL := u.String()
	st, err := store.Open(ctx, dbURL+"&pool_max_conns=12")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, loc) // sábado
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migração precisa poder rodar de novo: %v", err)
	}
	if err := st.PrepareDemo(ctx); err != nil {
		t.Fatal(err)
	}

	hub := api.NewHub(10)
	listenCtx, stop := context.WithCancel(ctx)
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		st.Listen(listenCtx, func() { close(ready) }, hub.Publish)
	}()
	<-ready
	cfg := api.Config{
		Studio: "Teste", AdminPassword: password, Location: loc,
		Now: func() time.Time { return now }, BookingLimit: bookingLimit,
	}
	for _, option := range options {
		option(&cfg)
	}
	srv := httptest.NewServer(api.New(cfg, st, hub, fstest.MapFS{"index.html": {Data: []byte("app")}}))
	t.Cleanup(func() { hub.Close(); srv.Close(); stop(); <-done })
	return env{srv, st, loc, time.Date(2027, 1, 4, 0, 0, 0, 0, loc), dbURL}
}

func (e env) at(h, m int) time.Time { return e.day.Add(time.Duration(h*60+m) * time.Minute) }

func send(t *testing.T, c *http.Client, method, url string, body any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(method, url, strings.NewReader(string(raw)))
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	res, err := c.Do(req)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func booking(start time.Time) map[string]any {
	return map[string]any{"serviceId": 2, "professionalId": 1, "start": start, "name": "Cliente Teste", "phone": "(11) 90000-0000"}
}

func loggedIn(t *testing.T, e env) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if code, body := send(t, c, "POST", e.URL+"/api/admin/login", map[string]string{"password": password}); code != 204 {
		t.Fatalf("login: %d %s", code, body)
	}
	return c
}

// Metade tenta 10:00 e metade 10:30. Como o serviço dura uma hora, todos
// disputam o mesmo período e só um pode vencer.
func TestConcurrentBookingsOnlyOneWins(t *testing.T) {
	t.Parallel()
	const n = 60
	e := setup(t, 1000)
	codes := make([]int, n)
	begin := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-begin
			codes[i], _ = send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(10, 30*(i%2))))
		})
	}
	close(begin)
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[201] != 1 || count[409] != n-1 {
		t.Fatalf("esperado 1 criada e %d conflitos, obtido %v", n-1, count)
	}
	busy, err := e.store.Busy(t.Context(), 1, agenda.Interval{Start: e.day, End: e.day.AddDate(0, 0, 1)})
	if err != nil || len(busy) != 1 {
		t.Fatalf("esperada 1 linha no banco, obtido %v (%v)", busy, err)
	}
}

func TestBookingValidation(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	with := func(key string, value any) map[string]any {
		b := booking(e.at(10, 0))
		b[key] = value
		return b
	}
	tests := []struct {
		name string
		body map[string]any
		want int
	}{
		{"nome vazio", with("name", "  "), 422},
		{"telefone curto", with("phone", "123"), 422},
		{"profissional não faz o serviço", with("professionalId", 3), 422},
		{"fora da grade", with("start", e.at(10, 7)), 422},
		{"almoço", with("start", e.at(12, 0)), 422},
		{"domingo", with("start", e.at(10, 0).AddDate(0, 0, -1)), 422},
		{"passado", with("start", e.at(10, 0).AddDate(0, 0, -7)), 422},
		{"longe demais", with("start", e.at(10, 0).AddDate(0, 0, 70)), 422},
		{"campo desconhecido", with("admin", true), 400},
		{"válida, em outro fuso", with("start", e.at(10, 0).UTC()), 201},
		{"repetida", booking(e.at(10, 0)), 409},
		{"encostada na anterior", booking(e.at(11, 0)), 201},
	}
	for _, tt := range tests {
		if code, body := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", tt.body); code != tt.want {
			t.Errorf("%s: esperado %d, obtido %d %s", tt.name, tt.want, code, body)
		}
	}
}

func TestBookingRateLimit(t *testing.T) {
	t.Parallel()
	e := setup(t, 1)
	send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(8, 0)))
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(9, 0))); code != 429 {
		t.Fatalf("esperado 429, obtido %d", code)
	}
}

func TestAdminFlow(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	agendaURL := e.URL + "/api/admin/agenda?date=2027-01-04"
	blocksURL := e.URL + "/api/admin/blocks"
	for _, r := range [][2]string{{"GET", agendaURL}, {"POST", blocksURL}, {"DELETE", e.URL + "/api/admin/bookings/1"}} {
		if code, _ := send(t, http.DefaultClient, r[0], r[1], nil); code != 401 {
			t.Errorf("%s %s sem sessão: esperado 401, obtido %d", r[0], r[1], code)
		}
	}
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/admin/login", map[string]string{"password": "errada"}); code != 401 {
		t.Errorf("senha errada: %d", code)
	}
	c := loggedIn(t, e)

	block := map[string]any{"professionalId": 1, "date": "2027-01-04", "start": "08:00", "end": "09:00", "note": "Reunião"}
	if code, body := send(t, c, "POST", blocksURL, block); code != 201 {
		t.Fatalf("bloqueio: %d %s", code, body)
	}
	if code, _ := send(t, c, "POST", e.URL+"/api/bookings", booking(e.at(8, 30))); code != 409 {
		t.Errorf("reserva sobre bloqueio: esperado 409, obtido %d", code)
	}
	if code, _ := send(t, c, "POST", blocksURL, block); code != 409 {
		t.Errorf("bloqueio repetido: esperado 409, obtido %d", code)
	}

	_, body := send(t, c, "GET", agendaURL, nil)
	var got struct{ Entries []store.Entry }
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Entries) != 1 || got.Entries[0].Note != "Reunião" {
		t.Fatalf("agenda inesperada: %s (%v)", body, err)
	}
	cancelURL := fmt.Sprintf("%s/api/admin/bookings/%d", e.URL, got.Entries[0].ID)
	if code, _ := send(t, c, "DELETE", cancelURL, nil); code != 204 {
		t.Errorf("cancelar: %d", code)
	}
	if code, _ := send(t, c, "DELETE", cancelURL, nil); code != 404 {
		t.Errorf("cancelar de novo: esperado 404, obtido %d", code)
	}
	if code, _ := send(t, c, "POST", e.URL+"/api/bookings", booking(e.at(8, 0))); code != 201 {
		t.Errorf("horário liberado deveria aceitar reserva, obtido %d", code)
	}

	// O cookie antigo não pode continuar valendo depois de sair.
	u, _ := url.Parse(e.URL + "/api/admin/")
	old := c.Jar.Cookies(u)
	send(t, c, "POST", e.URL+"/api/admin/logout", nil)
	c.Jar.SetCookies(u, old)
	if code, _ := send(t, c, "GET", agendaURL, nil); code != 401 {
		t.Errorf("sessão encerrada: esperado 401, obtido %d", code)
	}
}

func TestCrossOriginPostIsRejected(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	req, _ := http.NewRequest("POST", e.URL+"/api/admin/login", strings.NewReader("{}"))
	req.Header.Set("Origin", "https://outro.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("esperado 403, obtido %d", res.StatusCode)
	}
}

func TestBookingIsAnnouncedLive(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.URL+"/api/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(15, 0))); code != 201 {
		t.Fatalf("reserva: %d", code)
	}
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if sc.Text() == "data: 1" {
			return
		}
	}
	t.Fatalf("aviso não chegou: %v", sc.Err())
}

func TestDemoVisitIsReadOnlyAndMasked(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000, func(c *api.Config) { c.Demo = true })
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(10, 0))); code != 201 {
		t.Fatalf("reserva: %d", code)
	}
	admin := loggedIn(t, e)
	block := map[string]any{"professionalId": 1, "date": "2027-01-04", "start": "08:00", "end": "09:00", "note": "Assunto interno"}
	send(t, admin, "POST", e.URL+"/api/admin/blocks", block)

	jar, _ := cookiejar.New(nil)
	visitor := &http.Client{Jar: jar}
	if code, body := send(t, visitor, "POST", e.URL+"/api/admin/demo", nil); code != 204 {
		t.Fatalf("visita: %d %s", code, body)
	}
	agendaURL := e.URL + "/api/admin/agenda?date=2027-01-04"
	code, body := send(t, visitor, "GET", agendaURL, nil)
	if code != 200 || !strings.Contains(body, "C••• T•••") || !strings.Contains(body, "11•••••••00") {
		t.Errorf("agenda mascarada: %d %s", code, body)
	}
	for _, secret := range []string{"Cliente", "11900000000", "Assunto"} {
		if strings.Contains(body, secret) {
			t.Errorf("dado real vazou para o visitante: %q em %s", secret, body)
		}
	}
	block["start"], block["end"] = "15:00", "16:00"
	if code, _ := send(t, visitor, "POST", e.URL+"/api/admin/blocks", block); code != 403 {
		t.Errorf("visitante bloqueando: esperado 403, obtido %d", code)
	}
	if code, _ := send(t, visitor, "DELETE", e.URL+"/api/admin/bookings/1", nil); code != 403 {
		t.Errorf("visitante cancelando: esperado 403, obtido %d", code)
	}
	if _, body := send(t, admin, "GET", agendaURL, nil); !strings.Contains(body, "Cliente Teste") {
		t.Errorf("o estúdio deveria ver o nome completo: %s", body)
	}
	if code, _ := send(t, visitor, "POST", e.URL+"/api/admin/logout", nil); code != 204 {
		t.Errorf("sair da visita: %d", code)
	}
}

func TestDemoVisitDoesNotExistOutsideDemo(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/admin/demo", nil); code != 404 {
		t.Errorf("esperado 404, obtido %d", code)
	}
}

func TestDemoResetRunsOncePerDay(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	ctx := t.Context()
	visitorEntries := func() (total, visitors int) {
		t.Helper()
		list, err := e.store.Entries(ctx, agenda.Interval{Start: e.day.AddDate(0, 0, -7), End: e.day.AddDate(0, 0, 30)})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range list {
			if entry.Customer == "Cliente Teste" {
				visitors++
			}
		}
		return len(list), visitors
	}
	reset := func(day time.Time, want bool) {
		t.Helper()
		if done, err := e.store.ResetDemo(ctx, day); err != nil || done != want {
			t.Fatalf("renovação em %s: %v, %v", day.Format(time.DateOnly), done, err)
		}
	}
	reset(e.day, true)
	samples, _ := visitorEntries()
	if samples == 0 {
		t.Fatal("a renovação deveria criar reservas de exemplo")
	}
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(15, 0))); code != 201 {
		t.Fatalf("reserva: %d", code)
	}
	reset(e.day.Add(23*time.Hour), false)
	if _, visitors := visitorEntries(); visitors != 1 {
		t.Fatal("a reserva não pode sumir no mesmo dia")
	}

	// Na virada do dia, várias instâncias tentam limpar e só uma consegue.
	var wg sync.WaitGroup
	results := make([]bool, 4)
	for i := range results {
		wg.Go(func() {
			done, err := e.store.ResetDemo(ctx, e.day.AddDate(0, 0, 1))
			if err != nil {
				t.Error(err)
			}
			results[i] = done
		})
	}
	wg.Wait()
	wins := 0
	for _, done := range results {
		if done {
			wins++
		}
	}
	if total, visitors := visitorEntries(); wins != 1 || visitors != 0 || total == 0 {
		t.Fatalf("limpezas %d, reservas de visitantes %d, total %d", wins, visitors, total)
	}
}

// Ligar DEMO_MODE por engano em um banco real não pode apagar nada.
func TestDemoNeverTouchesRealDatabase(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, e.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "DELETE FROM demo"); err != nil {
		t.Fatal(err)
	}
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(10, 0))); code != 201 {
		t.Fatalf("reserva: %d", code)
	}
	if err := e.store.PrepareDemo(ctx); !errors.Is(err, store.ErrNotDemo) {
		t.Errorf("esperado ErrNotDemo, obtido %v", err)
	}
	if done, err := e.store.ResetDemo(ctx, e.day.AddDate(0, 0, 5)); done || err != nil {
		t.Errorf("a limpeza não deveria rodar: %v, %v", done, err)
	}
	busy, err := e.store.Busy(ctx, 1, agenda.Interval{Start: e.day, End: e.day.AddDate(0, 0, 1)})
	if err != nil || len(busy) != 1 {
		t.Errorf("a reserva real deveria continuar: %v, %v", busy, err)
	}
}

func TestLoginLimitUsesConfiguredIPHeader(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000, func(c *api.Config) { c.BehindProxy, c.ClientIPHeader = true, "X-Real-IP" })
	try := func(realIP, forwarded string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", e.URL+"/api/admin/login", strings.NewReader(`{"password":"errada"}`))
		req.Header.Set("X-Real-IP", realIP)
		req.Header.Set("X-Forwarded-For", forwarded)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := range 8 {
		if code := try("198.51.100.1", fmt.Sprintf("203.0.113.%d", i)); code != 401 {
			t.Fatalf("tentativa %d: esperado 401, obtido %d", i+1, code)
		}
	}
	if code := try("198.51.100.1", "203.0.113.99"); code != 429 {
		t.Errorf("trocar X-Forwarded-For não pode driblar o limite: obtido %d", code)
	}
	if code := try("198.51.100.2", "203.0.113.99"); code != 401 {
		t.Errorf("outro visitante não pode ser bloqueado junto: obtido %d", code)
	}
}

func TestPublicRace(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000, func(c *api.Config) { c.Demo = true })
	// Vários visitantes ao mesmo tempo: cada teste tem exatamente um vencedor.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			code, body := send(t, http.DefaultClient, "POST", e.URL+"/api/race", nil)
			var got struct{ Attempts []store.Attempt }
			if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil || len(got.Attempts) != 60 {
				t.Errorf("resposta inesperada: %d %v %s", code, err, body)
				return
			}
			won := 0
			for _, a := range got.Attempts {
				if a.Won {
					won++
				}
			}
			if won != 1 {
				t.Errorf("esperado 1 vencedor, obtido %d", won)
			}
		})
	}
	wg.Wait()
	conn, err := pgx.Connect(t.Context(), e.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	var left, booked int
	if err := conn.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM races), (SELECT count(*) FROM bookings)").Scan(&left, &booked); err != nil || left != 0 || booked != 0 {
		t.Errorf("o teste não pode deixar rastros: %d testes, %d reservas (%v)", left, booked, err)
	}
	for range 8 {
		send(t, http.DefaultClient, "POST", e.URL+"/api/race", nil)
	}
	if code, _ := send(t, http.DefaultClient, "POST", e.URL+"/api/race", nil); code != 429 {
		t.Errorf("esperado limite de uso, obtido %d", code)
	}
}

func TestAvailabilitySeparatesFreeFromTaken(t *testing.T) {
	t.Parallel()
	e := setup(t, 1000)
	send(t, http.DefaultClient, "POST", e.URL+"/api/bookings", booking(e.at(10, 0)))
	_, body := send(t, http.DefaultClient, "GET", e.URL+"/api/availability?service=2&professional=1&days=3", nil)
	var got struct {
		Days []struct{ Slots, Taken []time.Time }
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Days) != 3 {
		t.Fatalf("resposta inesperada: %s (%v)", body, err)
	}
	var taken []string
	for _, slot := range got.Days[2].Taken {
		taken = append(taken, slot.Format("15:04"))
	}
	// A aula das 10:00 dura uma hora e também impede começar às 9:30 e às 10:30.
	if strings.Join(taken, " ") != "09:30 10:00 10:30" {
		t.Errorf("ocupados: %v", taken)
	}
}
