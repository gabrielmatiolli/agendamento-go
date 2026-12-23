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

const DAYS = 14;

export function Booking({ catalog }: { catalog: Catalog }) {
  const [serviceId, setServiceId] = useState<number>();
  const [professionalId, setProfessionalId] = useState<number>();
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
      <section className="done">
        <h1 ref={doneTitle} tabIndex={-1}>
          Horário reservado
        </h1>
        <p className="done-when">
          {formatDay(date, longDay)}, {time(done.start)} às {time(done.end)}
        </p>
        <p>
          {service.name} com {professional.name}. O pagamento de {formatPrice(service.priceCents)} é feito no estúdio.
        </p>
        <p className="muted">Anote o horário: esta demonstração não envia mensagem de confirmação.</p>
        <button
          className="secondary"
          onClick={() => {
            setDone(undefined);
            resetTimes();
            void refresh();
          }}
        >
          Reservar outro horário
        </button>
      </section>
    );
  }

  const day = days?.find((d) => d.date === date);
  const hour = (iso: string) => Number(time(iso).slice(0, 2));
  const periods = [
    { label: "Manhã", slots: day?.slots.filter((s) => hour(s) < 12) ?? [] },
    { label: "Tarde", slots: day?.slots.filter((s) => hour(s) >= 12 && hour(s) < 18) ?? [] },
    { label: "Noite", slots: day?.slots.filter((s) => hour(s) >= 18) ?? [] },
  ].filter((p) => p.slots.length > 0);

  return (
    <>
      <h1>Reserve seu horário</h1>
      {catalog.demo && (
        <p className="demo-note">
          Estúdio fictício para demonstração. Use nome e telefone inventados: as reservas são apagadas todo dia. Depois,{" "}
          <a href="/estudio">veja a agenda do estúdio</a>.
        </p>
      )}
      <div className="booking">
        <div className="choices">
          <fieldset>
            <legend>O que você quer fazer?</legend>
            <div className="services">
              {catalog.services.map((s) => (
                <label key={s.id} className="option service">
                  <input type="radio" name="servico" checked={s.id === serviceId} onChange={() => chooseService(s.id)} />
                  <span className="service-name">{s.name}</span>
                  <span className="service-price">{formatPrice(s.priceCents)}</span>
                  <span className="service-info">
                    {s.description} {s.durationMin} min.
                  </span>
                </label>
              ))}
            </div>
          </fieldset>

          {service && (
            <fieldset>
              <legend>Com quem?</legend>
              <div className="people">
                {available.map((p) => (
                  <label key={p.id} className="option person">
                    <input
                      type="radio"
                      name="profissional"
                      checked={p.id === professionalId}
                      onChange={() => chooseProfessional(p.id)}
                    />
                    <strong>{p.name}</strong>
                    <span>{p.role}</span>
                  </label>
                ))}
              </div>
            </fieldset>
          )}

          {professional && (
            <section id="horarios" aria-label="Dia e horário">
              <h2>Quando?</h2>
              <p className="notice" role="status">
                {notice}
              </p>
              {loadError && (
                <div className="problem" role="alert">
                  <p>{loadError}</p>
                  <button className="secondary" onClick={() => void refresh()}>
                    Tentar de novo
                  </button>
                </div>
              )}
              {!days && !loadError && <p className="muted">Buscando horários…</p>}
              {days && (
                <>
                  <div className="days">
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
                        <span>{formatDay(d.date, { month: "short" }).replace(".", "")}</span>
                      </button>
                    ))}
                  </div>
                  {periods.map((p) => (
                    <div key={p.label} className="period">
                      <h3>{p.label}</h3>
                      <div className="slots">
                        {p.slots.map((s) => (
                          <button
                            key={s}
                            className="slot"
                            aria-pressed={s === slot}
                            onClick={() => {
                              setSlot(s);
                              setNotice("");
                            }}
                          >
                            {time(s)}
                          </button>
                        ))}
                      </div>
                    </div>
                  ))}
                  {periods.length === 0 && (
                    <p className="muted">Sem horários livres {date ? "neste dia" : "nas próximas duas semanas"}.</p>
                  )}
                </>
              )}
            </section>
          )}

          {slot && date && (
            <div className="continue">
              <span>
                {formatDay(date, { weekday: "short", day: "numeric", month: "short" })}, {time(slot)}
              </span>
              <a className="primary" href="#dados">
                Continuar
              </a>
            </div>
          )}
        </div>

        <section id="dados" className={slot ? "summary" : "summary summary-empty"} aria-label="Sua reserva">
          <h2>Sua reserva</h2>
          {service && professional && slot && date ? (
            <>
              <p className="summary-when">
                {formatDay(date, longDay)}, {time(slot)}
              </p>
              <p>
                {service.name} com {professional.name}
                <br />
                {service.durationMin} min, {formatPrice(service.priceCents)}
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
            <p className="muted">Escolha o serviço e o horário para continuar.</p>
          )}
        </section>
      </div>
    </>
  );
}
