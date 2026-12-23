import { useCallback, useEffect, useRef, useState, type CSSProperties, type FormEvent } from "react";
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
  const [date, setDate] = useState(() => {
    const day = new URLSearchParams(location.search).get("dia") ?? "";
    return /^\d{4}-\d{2}-\d{2}$/.test(day) && !Number.isNaN(Date.parse(day)) ? day : catalog.today;
  });
  const [entries, setEntries] = useState<Entry[]>();
  const [loggedIn, setLoggedIn] = useState<boolean>();
  const [error, setError] = useState("");
  const [openId, setOpenId] = useState<number>();
  const [shown, setShown] = useState(catalog.professionals[0]?.id); // no celular, uma coluna por vez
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
    setOpenId(undefined);
    setDate(to);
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

  const minutes = (iso: string) => {
    const [h = 0, m = 0] = formatTime(iso, catalog.timeZone).split(":").map(Number);
    return h * 60 + m;
  };
  const time = (iso: string) => formatTime(iso, catalog.timeZone);
  const list = entries ?? [];
  const from = Math.min(8, ...list.map((e) => Math.floor(minutes(e.start) / 60)));
  // Um intervalo que termina à meia-noite fecha o dia, não volta para 00:00.
  const endOf = (e: Entry) => minutes(e.start) + (Date.parse(e.end) - Date.parse(e.start)) / 60_000;
  const to = Math.min(24, Math.max(20, ...list.map((e) => Math.ceil(endOf(e) / 60))));
  const at = (n: number) => `calc(${n - from * 60} * var(--minute))`;
  const now = minutes(new Date().toISOString());
  const open = list.find((e) => e.id === openId);

  return (
    <section className="stage studio">
      <div className="wrap">
        <div className="studio-head">
          <h1>{formatDay(date, longDay)}</h1>
          <button className="link" onClick={logout}>
            Sair
          </button>
        </div>
        <div className="toolbar">
          <button className="ghost" onClick={() => go(addDays(date, -1))} aria-label="Dia anterior">
            ←
          </button>
          <button className="ghost" onClick={() => go(catalog.today)}>
            Hoje
          </button>
          <button className="ghost" onClick={() => go(addDays(date, 1))} aria-label="Próximo dia">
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
          <p className="visit-note">
            Visita só para leitura, com nomes e telefones mascarados. Reserve um horário em outra aba e veja a agenda
            mudar aqui.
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
        {!entries && !error && <p className="visit-note">Carregando agenda…</p>}
        {entries && (
          <>
            <div className="who" role="group" aria-label="Profissional">
              {catalog.professionals.map((p) => (
                <button key={p.id} aria-pressed={p.id === shown} onClick={() => setShown(p.id)}>
                  {p.name.split(" ")[0]} <span>{entries.filter((e) => e.professionalId === p.id).length}</span>
                </button>
              ))}
            </div>
            <div className="board">
              <div className="hours" aria-hidden="true">
                {Array.from({ length: to - from + 1 }, (_, i) => (
                  <span key={i} style={{ top: at((from + i) * 60) }}>
                    {String(from + i).padStart(2, "0")}
                  </span>
                ))}
              </div>
              {catalog.professionals.map((p) => {
                const mine = entries.filter((e) => e.professionalId === p.id);
                return (
                  <section key={p.id} className={p.id === shown ? "column" : "column column-other"}>
                    <h2>{p.name}</h2>
                    {mine.length === 0 && <p className="column-empty">Nada marcado.</p>}
                    <ul className="lane" style={{ height: `calc(${(to - from) * 60} * var(--minute))` }}>
                      {mine.map((e) => (
                        <li
                          key={e.id}
                          style={{
                            top: at(minutes(e.start)),
                            height: `calc(${endOf(e) - minutes(e.start)} * var(--minute))`,
                          }}
                        >
                          <button className={e.service ? "entry" : "entry entry-block"} onClick={() => setOpenId(e.id)}>
                            <strong>{e.service ? e.customer : "Bloqueado"}</strong>
                            <span>
                              {time(e.start)} {e.service ?? e.note}
                            </span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  </section>
                );
              })}
              {date === catalog.today && now >= from * 60 && now <= to * 60 && (
                <div className="now" style={{ "--at": at(now) } as CSSProperties} aria-hidden="true" />
              )}
            </div>
          </>
        )}
        {open && (
          <EntryDialog
            key={open.id}
            entry={open}
            when={`${time(open.start)} às ${time(open.end)}`}
            professional={catalog.professionals.find((p) => p.id === open.professionalId)?.name ?? ""}
            readOnly={readOnly}
            onClose={() => setOpenId(undefined)}
            onChanged={refresh}
          />
        )}
      </div>
    </section>
  );
}

function EntryDialog({
  entry,
  when,
  professional,
  readOnly,
  onClose,
  onChanged,
}: {
  entry: Entry;
  when: string;
  professional: string;
  readOnly: boolean;
  onClose: () => void;
  onChanged: () => Promise<void>;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);

  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal();
  }, []);

  async function cancel() {
    if (sending) return;
    setSending(true);
    setError("");
    try {
      await api(`/admin/bookings/${entry.id}`, "DELETE");
      dialog.current?.close();
      await onChanged();
    } catch (e) {
      setError(messageOf(e));
      setSending(false);
    }
  }

  return (
    <dialog
      ref={dialog}
      className="detail"
      aria-labelledby="detail-title"
      onClose={onClose}
      onClick={(e) => e.target === dialog.current && dialog.current.close()}
    >
      <div className="detail-body">
        <h2 id="detail-title">{entry.service ? entry.customer : "Horário bloqueado"}</h2>
        <p>
          <strong>{when}</strong>, com {professional}
          <br />
          {entry.service ?? entry.note}
        </p>
        {entry.phone &&
          (readOnly ? (
            <p>{formatPhone(entry.phone)}</p>
          ) : (
            <a className="link" href={`tel:+55${entry.phone}`}>
              {formatPhone(entry.phone)}
            </a>
          ))}
        {error && (
          <p className="field-error" role="alert">
            {error}
          </p>
        )}
        <div className="detail-actions">
          <button className="secondary" onClick={() => dialog.current?.close()}>
            Fechar
          </button>
          {!readOnly && (
            <button className="danger" onClick={() => void cancel()} aria-disabled={sending}>
              {entry.service ? "Cancelar reserva" : "Desbloquear"}
            </button>
          )}
        </div>
      </div>
    </dialog>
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
    <section className="stage studio-login">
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
    </section>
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
