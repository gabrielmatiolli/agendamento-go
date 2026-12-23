import { StrictMode, useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Booking } from "./Booking";
import { Studio } from "./Studio";
import { api, messageOf, type Catalog } from "./lib";
import "./style.css";

function App() {
  const [catalog, setCatalog] = useState<Catalog>();
  const [error, setError] = useState("");
  const inStudio = location.pathname.startsWith("/estudio");

  const load = useCallback(() => {
    setError("");
    api<Catalog>("/catalog").then(setCatalog, (e) => setError(messageOf(e)));
  }, []);
  useEffect(load, [load]);
  useEffect(() => {
    if (catalog) document.title = `${inStudio ? "Agenda" : "Reservar horário"} | ${catalog.studio}`;
  }, [catalog, inStudio]);

  return (
    <>
      <header className="top">
        <a className="brand" href="/">
          <img src="/favicon.svg" alt="" width="32" height="32" />
          {catalog?.studio ?? "Agendamento"}
        </a>
        <a className="top-link" href={inStudio ? "/" : "/estudio"}>
          {inStudio ? "Página de reserva" : "Área do estúdio"}
        </a>
      </header>
      <main>
        {error ? (
          <div className="problem" role="alert">
            <p>{error}</p>
            <button className="secondary" onClick={load}>
              Tentar de novo
            </button>
          </div>
        ) : !catalog ? (
          <p className="muted">Carregando…</p>
        ) : inStudio ? (
          <Studio catalog={catalog} />
        ) : (
          <Booking catalog={catalog} />
        )}
      </main>
    </>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
