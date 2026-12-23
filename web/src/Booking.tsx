import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
  ApiError,
  api,
  formatDay,
  formatPrice,
  formatTime,
  longDay,
  messageOf,
  useAgendaChanges,
  type Catalog,
  type Day,
} from "./lib";
import { Bob, Plumb } from "./Plumb";

const DAYS = 14;

export function Booking({ catalog }: { catalog: Catalog }) {
  // Já abre com uma escolha feita, para a régua do dia aparecer de cara.
  const [serviceId, setServiceId] = useState(catalog.services[0]?.id);
  const [professionalId, setProfessionalId] = useState(
    catalog.professionals.find((p) => p.serviceIds.includes(catalog.services[0]?.id ?? 0))?.id,
  );
  const [days, setDays] = useState<Day[]>();
  const [date, setDate] = useState<string>();
  const [slot, setSlot] = useState<string>();
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState("");
  const [loadError, setLoadError] = useState("");
  const [formError, setFormError] = useState("");
  const [done, setDone] = useState<{ start: string; end: string }>();
  // Horários que outra pessoa ocupou enquanto esta tela estava aberta.
  const [closed, setClosed] = useState<string[]>([]);
  const free = useRef<string[]>([]);
  const stage = useRef<HTMLElement>(null);
  const request = useRef(0);
  const submitting = useRef(false);
  const doneTitle = useRef<HTMLHeadingElement>(null);

  const service = catalog.services.find((s) => s.id === serviceId);
  const professional = catalog.professionals.find((p) => p.id === professionalId);
  const available = catalog.professionals.filter((p) => serviceId && p.serviceIds.includes(serviceId));
  const time = (iso: string) => formatTime(iso, catalog.timeZone);

  const refresh = useCallback(async () => {
    if (!serviceId || !professionalId) return;
    const current = ++request.current;
    try {
      const res = await api<{ days: Day[] }>(
        `/availability?service=${serviceId}&professional=${professionalId}&days=${DAYS}`,
      );
      // Ignora respostas antigas que chegam depois de uma mais nova.
      if (current !== request.current) return;
      setLoadError("");
      const taken = res.days.flatMap((d) => d.taken);
      const justClosed = free.current.filter((s) => taken.includes(s));
      if (justClosed.length) setClosed((c) => [...c, ...justClosed]);
      free.current = res.days.flatMap((d) => d.slots);
      setDays(res.days);
    } catch (e) {
      if (current === request.current) setLoadError(messageOf(e));
    }
  }, [serviceId, professionalId]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useAgendaChanges((id) => {
    if (id === null || id === professionalId) void refresh();
  });

  // Mantém o dia e o horário escolhidos coerentes com o que ainda está livre.
  useEffect(() => {
    if (!days) return;
    if (!days.some((d) => d.date === date)) setDate(days.find((d) => d.slots.length > 0)?.date);
    if (slot && !submitting.current && !done && !days.some((d) => d.slots.includes(slot))) {
      setNotice(`O horário das ${formatTime(slot, catalog.timeZone)} acabou de ser reservado. Escolha outro.`);
      setSlot(undefined);
    }
  }, [days, date, slot, done, catalog.timeZone]);

  useEffect(() => {
    if (done) doneTitle.current?.focus();
  }, [done]);

  function resetTimes() {
    request.current++;
    free.current = [];
    setClosed([]);
    setDays(undefined);
    setDate(undefined);
    setSlot(undefined);
    setNotice("");
    setFormError("");
  }

  function chooseService(id: number) {
    if (id === serviceId) return;
    resetTimes();
    setServiceId(id);
    const people = catalog.professionals.filter((p) => p.serviceIds.includes(id));
    if (!people.some((p) => p.id === professionalId)) setProfessionalId(people[0]?.id);
  }

  function chooseProfessional(id: number) {
    if (id === professionalId) return;
    resetTimes();
    setProfessionalId(id);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!slot || submitting.current) return;
    submitting.current = true;
    setSending(true);
    setFormError("");
    try {
      setDone(await api("/bookings", "POST", { serviceId, professionalId, start: slot, name, phone }));
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setNotice(err.message);
        setSlot(undefined);
        document.getElementById("horarios")?.scrollIntoView();
      } else {
        setFormError(messageOf(err));
      }
      void refresh();
    } finally {
      submitting.current = false;
      setSending(false);
    }
  }

  if (done && service && professional && date) {
    return (
      <section className="stage stage-done">
        <div className="done-plumb" aria-hidden="true">
          <Bob />
        </div>
        <div className="done">
          <h1 ref={doneTitle} tabIndex={-1}>
            Horário reservado
          </h1>
          <p className="done-when">
            {formatDay(date, longDay)}, {time(done.start)} às {time(done.end)}
          </p>
          <p>
            {service.name} com {professional.name}. O pagamento de {formatPrice(service.priceCents)} é feito no estúdio.
          </p>
          <p>Anote o horário: esta demonstração não envia mensagem de confirmação.</p>
          <div className="done-actions">
            {catalog.demo && (
              <a className="primary" href={`/estudio?dia=${date}`}>
                Ver na agenda do estúdio
              </a>
            )}
            <button
              className="ghost"
              onClick={() => {
                setDone(undefined);
                resetTimes();
                void refresh();
              }}
            >
              Reservar outro horário
            </button>
          </div>
        </div>
      </section>
    );
  }

  const day = days?.find((d) => d.date === date);
  const rows = day
    ? [...day.slots.map((at) => ({ at, free: true })), ...day.taken.map((at) => ({ at, free: false }))].sort((a, b) =>
        a.at.localeCompare(b.at),
      )
    : [];
  // Sem escolha, o prumo espera no primeiro horário livre.
  const mark = slot ?? day?.slots[0];

  const status = (
    <p className="notice" role="status">
      {notice}
    </p>
  );

  return (
    <section className="stage" ref={stage}>
      <Plumb stage={stage} target={`${serviceId}/${professionalId}/${mark}`} />
      <div className="wrap booking">
        <div className="pick">
          <h1>
            Seu horário, <span>no prumo.</span>
          </h1>
          <div className="selects">
            <label>
              Serviço
              <select value={serviceId} onChange={(e) => chooseService(Number(e.target.value))}>
                {catalog.services.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Com
              <select value={professionalId} onChange={(e) => chooseProfessional(Number(e.target.value))}>
                {available.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {service && (
            <p className="terms">
              <strong>
                {service.durationMin} min, {formatPrice(service.priceCents)}.
              </strong>{" "}
              {service.description}
            </p>
          )}
          {days && (
            <div className="days" role="group" aria-label="Dia">
              {days.map((d) => (
                <button
                  key={d.date}
                  className="day"
                  aria-pressed={d.date === date}
                  aria-label={`${formatDay(d.date, longDay)}${d.slots.length ? "" : ", sem horários"}`}
                  disabled={d.slots.length === 0}
                  onClick={() => {
                    setDate(d.date);
                    setSlot(undefined);
                    setNotice("");
                  }}
                >
                  <span>{formatDay(d.date, { weekday: "short" }).replace(".", "")}</span>
                  <strong>{formatDay(d.date, { day: "numeric" })}</strong>
                </button>
              ))}
            </div>
          )}
        </div>

        <section id="horarios" className="ruler-wrap" aria-label="Horários">
          <h2 className="ruler-day">{date ? formatDay(date, longDay) : "Horários"}</h2>
          {loadError && (
            <div className="problem" role="alert">
              <p>{loadError}</p>
              <button className="secondary" onClick={() => void refresh()}>
                Tentar de novo
              </button>
            </div>
          )}
          {!days && !loadError && <p className="ruler-message">Buscando horários…</p>}
          {days && !day?.slots.length && (
            <p className="ruler-message">Sem horários livres {date ? "neste dia" : "nas próximas duas semanas"}.</p>
          )}
          <ol className="ruler" data-ruler>
            {rows.map((r, i) => {
              const label = time(r.at);
              const previous = rows[i - 1];
              const pause = previous && Date.parse(r.at) - Date.parse(previous.at) > 30 * 60_000;
              const kind = label.endsWith("00") ? "tick tick-hour" : "tick";
              return (
                <li key={r.at} className={pause ? "after-pause" : undefined} data-plumb={r.at === mark ? "" : undefined}>
                  {r.free ? (
                    <button
                      className={kind}
                      aria-pressed={r.at === slot}
                      onClick={() => {
                        setSlot(r.at);
                        setNotice("");
                      }}
                    >
                      {label}
                    </button>
                  ) : (
                    <p className={`${kind} tick-taken${closed.includes(r.at) ? " tick-closed" : ""}`}>
                      {label} <span>{closed.includes(r.at) ? "acabou de fechar" : "ocupado"}</span>
                    </p>
                  )}
                </li>
              );
            })}
          </ol>
          <div className="bar">
            {status}
            {slot && date && (
              <div className="bar-next">
                <span>
                  {formatDay(date, { weekday: "short", day: "numeric", month: "short" })}, {time(slot)}
                </span>
                <a className="primary" href="#dados">
                  Continuar
                </a>
              </div>
            )}
          </div>
        </section>

        <section id="dados" className={slot ? "sheet" : "sheet sheet-empty"} aria-label="Sua reserva">
          {status}
          {service && professional && slot && date ? (
            <>
              <h2>
                {formatDay(date, longDay)}, {time(slot)}
              </h2>
              <p>
                {service.name} com {professional.name}, {formatPrice(service.priceCents)} pagos no estúdio.
              </p>
              <form onSubmit={submit}>
                <label>
                  Nome
                  <input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    autoComplete="name"
                    required
                    minLength={2}
                    maxLength={80}
                  />
                </label>
                <label>
                  Telefone com DDD
                  <input
                    value={phone}
                    onChange={(e) => setPhone(e.target.value)}
                    type="tel"
                    autoComplete="tel-national"
                    placeholder="(11) 90000-0000"
                    required
                    maxLength={20}
                  />
                </label>
                {catalog.demo && (
                  <p className="demo-note">
                    Estúdio fictício: use nome e telefone inventados. As reservas são apagadas todo dia.
                  </p>
                )}
                {formError && (
                  <p className="field-error" role="alert">
                    {formError}
                  </p>
                )}
                <button className="primary" disabled={sending}>
                  {sending ? "Reservando…" : "Reservar horário"}
                </button>
              </form>
            </>
          ) : (
            <p>Toque em um horário da régua para reservar.</p>
          )}
        </section>
      </div>
    </section>
  );
}
