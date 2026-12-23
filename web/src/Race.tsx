import { useState, type CSSProperties } from "react";
import { api, messageOf } from "./lib";
import { Bob } from "./Plumb";

type Attempt = { won: boolean; ms: number };

const SIZE = 60;
const SLOW_MOTION = 1400; // duração da queda mais lenta na tela, em ms

const ms = (n: number) => `${new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 }).format(Math.max(n, 1))} ms`;

export function Race() {
  const [phase, setPhase] = useState<"idle" | "running" | "done">("idle");
  const [attempts, setAttempts] = useState<Attempt[]>([]);
  const [error, setError] = useState("");

  async function run() {
    if (phase === "running") return;
    setPhase("running");
    setError("");
    try {
      const [res] = await Promise.all([
        api<{ attempts: Attempt[] }>("/race", "POST"),
        // Dá tempo de ver as linhas saindo juntas.
        new Promise((r) => setTimeout(r, 600)),
      ]);
      setAttempts(res.attempts);
      setPhase("done");
    } catch (e) {
      setError(messageOf(e));
      setPhase("idle");
    }
  }

  const done = phase === "done";
  const times = attempts.map((a) => a.ms);
  const slowest = Math.max(...times, 1);
  const won = attempts.filter((a) => a.won).length;

  return (
    <section className="race" aria-labelledby="race-title">
      <div className="wrap race-grid">
        <div className="race-text">
          <h2 id="race-title">Tente quebrar</h2>
          <p>
            Dispare 60 reservas ao mesmo tempo para um único horário. O banco de dados precisa aceitar uma e recusar as
            outras.
          </p>
          <button className="primary" onClick={() => void run()} aria-disabled={phase === "running"}>
            {phase === "running" ? "Disparando…" : done ? "Disparar de novo" : "Disparar 60 reservas"}
          </button>
          {error && (
            <p className="race-error" role="alert">
              {error}
            </p>
          )}
        </div>
        <div className="race-stage">
          <div className={`threads threads-${phase}`} aria-hidden="true">
            {Array.from({ length: SIZE }, (_, i) => {
              const a = done ? attempts[i] : undefined;
              return (
                <span
                  key={i}
                  className={a?.won ? "thread thread-won" : "thread"}
                  style={{ "--wait": `${a ? (a.ms / slowest) * SLOW_MOTION : 0}ms` } as CSSProperties}
                >
                  {a?.won && <Bob className="thread-bob" />}
                </span>
              );
            })}
          </div>
          <p className="race-result" role="status">
            {done && (
              <>
                <strong>
                  {won} {won === 1 ? "aceita" : "aceitas"}, {attempts.length - won} recusadas.
                </strong>{" "}
                O banco respondeu à primeira em {ms(Math.min(...times))} e à última em {ms(slowest)}. Na tela, a queda
                está em câmera lenta.
              </>
            )}
          </p>
        </div>
        <p className="race-note">
          O teste é real e roda no servidor, com a mesma regra da agenda em uma tabela separada. Nenhum horário do
          estúdio é ocupado.
        </p>
      </div>
    </section>
  );
}
