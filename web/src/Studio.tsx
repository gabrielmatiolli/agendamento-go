import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
  ApiError,
  addDays,
  api,
  formatDay,
  formatPhone,
  formatTime,
  longDay,
  messageOf,
  useAgendaChanges,
  type Catalog,
  type Entry,
} from "./lib";

export function Studio({ catalog }: { catalog: Catalog }) {
  const [date, setDate] = useState(catalog.today);
  const [entries, setEntries] = useState<Entry[]>();
  const [loggedIn, setLoggedIn] = useState<boolean>();
  const [error, setError] = useState("");
  const [confirming, setConfirming] = useState<number>();
  const [blocking, setBlocking] = useState(false);
  const [readOnly, setReadOnly] = useState(true);
  const request = useRef(0);

  const refresh = useCallback(async () => {
    const current = ++request.current;
    try {
      const res = await api<{ entries: Entry[]; readOnly: boolean }>(`/admin/agenda?date=${date}`);
      if (current !== request.current) return;
      setEntries(res.entries);
      setReadOnly(res.readOnly);
      setLoggedIn(true);
      setError("");
    } catch (e) {
      if (current !== request.current) return;
      if (e instanceof ApiError && e.status === 401) setLoggedIn(false);
      else setError(messageOf(e));
    }
  }, [date]);

  useEffect(() => {
    void refresh();
  }, [refresh]);
  useAgendaChanges(() => {
    if (loggedIn) void refresh();
  });

  function go(to: string) {
    if (!to || to === date) return;
    setEntries(undefined);
    setConfirming(undefined);
    setDate(to);
  }

  async function cancel(id: number) {
    try {
      await api(`/admin/bookings/${id}`, "DELETE");
      setConfirming(undefined);
      await refresh();
    } catch (e) {
      setError(messageOf(e));
    }
  }

  async function logout() {
    try {
      await api("/admin/logout", "POST");
      setEntries(undefined);
      setLoggedIn(false);
    } catch (e) {
      setError(messageOf(e));
    }
  }

  if (loggedIn === false) return <Login demo={catalog.demo} onDone={refresh} />;

  const time = (iso: string) => formatTime(iso, catalog.timeZone);

  return (
    <>
      <div className="studio-head">
        <h1>{formatDay(date, longDay)}</h1>
        <button className="link" onClick={logout}>
          Sair
        </button>
      </div>
      <div className="toolbar">
        <button className="secondary" onClick={() => go(addDays(date, -1))} aria-label="Dia anterior">
          ←
        </button>
        <button className="secondary" onClick={() => go(catalog.today)} disabled={date === catalog.today}>
          Hoje
        </button>
        <button className="secondary" onClick={() => go(addDays(date, 1))} aria-label="Próximo dia">
          →
        </button>
        <input type="date" aria-label="Ir para o dia" value={date} onChange={(e) => go(e.target.value)} />
        {!readOnly && (
          <button className="primary" aria-expanded={blocking} onClick={() => setBlocking(!blocking)}>
            {blocking ? "Fechar" : "Bloquear horário"}
          </button>
        )}
      </div>
      {readOnly && entries && (
        <p className="demo-note">
          Visita só para leitura, com nomes e telefones mascarados. Com a senha, o estúdio também cancela reservas e
          bloqueia horários.
        </p>
      )}
      {blocking && !readOnly && (
        <BlockForm
          catalog={catalog}
          date={date}
          onDone={() => {
            setBlocking(false);
            void refresh();
          }}
        />
      )}
      {error && (
        <div className="problem" role="alert">
          <p>{error}</p>
          <button className="secondary" onClick={() => void refresh()}>
            Tentar de novo
          </button>
        </div>
      )}
      {!entries && !error && <p className="muted">Carregando agenda…</p>}
      {entries && (
        <div className="agenda">
          {catalog.professionals.map((p) => {
            const mine = entries.filter((e) => e.professionalId === p.id);
            return (
              <section key={p.id}>
                <h2>{p.name}</h2>
                {mine.length === 0 && <p className="muted">Nada marcado.</p>}
                <ul>
                  {mine.map((e) => (
                    <li key={e.id} className={e.service ? "entry" : "entry entry-block"}>
                      <p className="entry-time">
                        {time(e.start)} às {time(e.end)}
                      </p>
                      <p>
                        <strong>{e.service ? e.customer : "Bloqueado"}</strong>
                        <br />
                        {e.service ?? e.note}
                      </p>
                      <div className="entry-actions">
                        {readOnly ? (
                          e.phone && <span className="masked">{formatPhone(e.phone)}</span>
                        ) : confirming === e.id ? (
                          <>
                            <button className="danger" onClick={() => void cancel(e.id)}>
                              {e.service ? "Cancelar reserva" : "Desbloquear"}
                            </button>
                            <button className="link" onClick={() => setConfirming(undefined)}>
                              Manter
                            </button>
                          </>
                        ) : (
                          <>
                            {e.phone && (
                              <a className="link" href={`tel:+55${e.phone}`}>
                                {formatPhone(e.phone)}
                              </a>
                            )}
                            <button
                              className="link"
                              aria-label={`${e.service ? `Cancelar reserva de ${e.customer}` : "Desbloquear"}, ${time(e.start)}`}
                              onClick={() => setConfirming(e.id)}
                            >
                              {e.service ? "Cancelar" : "Desbloquear"}
                            </button>
                          </>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              </section>
            );
          })}
        </div>
      )}
    </>
  );
}

function Login({ demo, onDone }: { demo: boolean; onDone: () => Promise<void> }) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);

  async function enter(path: string, body?: unknown) {
    setSending(true);
    setError("");
    try {
      await api(path, "POST", body);
      await onDone();
    } catch (err) {
      setError(messageOf(err));
    } finally {
      setSending(false);
    }
  }

  return (
    <form
      className="login"
      onSubmit={(e) => {
        e.preventDefault();
        void enter("/admin/login", { password });
      }}
    >
      <h1>Área do estúdio</h1>
      {demo && (
        <div className="visit">
          <p>Conheça a agenda sem senha. Você vê tudo, mas não altera nada.</p>
          <button type="button" className="primary" disabled={sending} onClick={() => void enter("/admin/demo")}>
            Ver como estúdio
          </button>
        </div>
      )}
      <label>
        Senha
        <input
          type="password"
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
      </label>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <button className={demo ? "secondary" : "primary"} disabled={sending}>
        {sending ? "Entrando…" : "Entrar com senha"}
      </button>
    </form>
  );
}

function BlockForm({ catalog, date, onDone }: { catalog: Catalog; date: string; onDone: () => void }) {
  const [professionalId, setProfessionalId] = useState(catalog.professionals[0]?.id);
  const [start, setStart] = useState("12:00");
  const [end, setEnd] = useState("13:00");
  const [note, setNote] = useState("");
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await api("/admin/blocks", "POST", { professionalId, date, start, end, note });
      onDone();
    } catch (err) {
      setError(messageOf(err));
    }
  }

  return (
    <form className="block-form" onSubmit={submit}>
      <label>
        Profissional
        <select value={professionalId} onChange={(e) => setProfessionalId(Number(e.target.value))}>
          {catalog.professionals.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
      </label>
      <label>
        Início
        <input type="time" value={start} onChange={(e) => setStart(e.target.value)} required />
      </label>
      <label>
        Fim
        <input type="time" value={end} onChange={(e) => setEnd(e.target.value)} required />
      </label>
      <label>
        Motivo (opcional)
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={120} />
      </label>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <button className="primary">Bloquear</button>
    </form>
  );
}
