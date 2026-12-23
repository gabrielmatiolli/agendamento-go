import { useEffect, useRef } from "react";

export type Service = { id: number; name: string; description: string; durationMin: number; priceCents: number };
export type Professional = { id: number; name: string; role: string; serviceIds: number[] };
export type Catalog = {
  studio: string;
  demo: boolean;
  timeZone: string;
  today: string;
  services: Service[];
  professionals: Professional[];
};
export type Day = { date: string; slots: string[]; taken: string[] };
export type Entry = {
  id: number;
  professionalId: number;
  service: string | null;
  customer: string;
  phone: string;
  note: string;
  start: string;
  end: string;
};

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

export async function api<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers: body ? { "Content-Type": "application/json" } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, "Sem conexão. Confira sua internet e tente de novo.");
  }
  const text = await res.text();
  let data: unknown;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    throw new ApiError(res.status, "O servidor não respondeu como esperado. Tente de novo.");
  }
  if (!res.ok) throw new ApiError(res.status, (data as { error?: string })?.error ?? "Algo falhou. Tente de novo.");
  return data as T;
}

export const messageOf = (e: unknown) => (e instanceof ApiError ? e.message : "Algo falhou. Tente de novo.");

/** Chama fn quando a agenda muda e também ao reconectar, para recuperar o que passou. */
export function useAgendaChanges(fn: (professionalId: number | null) => void) {
  const latest = useRef(fn);
  useEffect(() => {
    latest.current = fn;
  });
  useEffect(() => {
    const source = new EventSource("/api/events");
    source.onopen = () => latest.current(null);
    source.onmessage = (e) => latest.current(Number(e.data));
    return () => source.close();
  }, []);
}

/** Datas "AAAA-MM-DD" são dias do calendário: formatadas em UTC para não mudar de dia. */
export const formatDay = (date: string, options: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat("pt-BR", { ...options, timeZone: "UTC" }).format(new Date(`${date}T12:00:00Z`));

export function addDays(date: string, n: number) {
  const d = new Date(`${date}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

export const formatTime = (iso: string, timeZone: string) =>
  new Intl.DateTimeFormat("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone }).format(new Date(iso));

export const formatPrice = (cents: number) =>
  new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" }).format(cents / 100);

export const formatPhone = (p: string) => `(${p.slice(0, 2)}) ${p.slice(2, -4)}-${p.slice(-4)}`;

export const longDay = { weekday: "long", day: "numeric", month: "long" } as const;
