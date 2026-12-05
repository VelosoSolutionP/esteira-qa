import type { Status } from "@/lib/api";

const corStatus: Record<string, string> = {
  passou: "bg-ok",
  falhou: "bg-ko",
  bloqueado: "bg-bl",
  pulado: "bg-sk",
  nao_executado: "bg-sk",
  verificado: "bg-ok",
  falhando: "bg-ko",
  parcial: "bg-bl",
  planejado: "bg-bl",
  sem_cenario: "bg-sk",
};

export function Etiqueta({ valor }: { valor: string }) {
  return (
    <span className={`inline-block rounded-full px-2 py-px text-xs font-semibold text-white ${corStatus[valor] ?? "bg-sk"}`}>
      {valor.replace("_", " ")}
    </span>
  );
}

export function Portao({ aprovado, integra = true }: { aprovado: boolean; integra?: boolean }) {
  if (!integra) return <span className="rounded-md bg-ko px-2 py-1 text-xs font-semibold text-white">registro adulterado</span>;
  return (
    <span className={`rounded-md px-2 py-1 text-xs font-semibold text-white ${aprovado ? "bg-ok" : "bg-ko"}`}>
      {aprovado ? "aprovado" : "barrado"}
    </span>
  );
}

const ordem: Status[] = ["passou", "falhou", "bloqueado", "pulado", "nao_executado"];

export function BarraStatus({ porStatus }: { porStatus: Record<Status, number> }) {
  const total = ordem.reduce((s, k) => s + (porStatus[k] ?? 0), 0);
  if (!total) return <div className="h-2 rounded bg-zinc-200 dark:bg-zinc-800" />;
  return (
    <div
      className="flex h-2 overflow-hidden rounded bg-zinc-200 dark:bg-zinc-800"
      role="img"
      aria-label={ordem.map((k) => `${k} ${porStatus[k] ?? 0}`).join(", ")}
    >
      {ordem.map((k) =>
        porStatus[k] ? <i key={k} className={corStatus[k]} style={{ flex: porStatus[k] }} title={`${k}: ${porStatus[k]}`} /> : null,
      )}
    </div>
  );
}

export function Kpi({ valor, rotulo }: { valor: React.ReactNode; rotulo: string }) {
  return (
    <div className="cartao p-4">
      <div className="text-2xl font-semibold tabular-nums">{valor}</div>
      <div className="text-xs text-zinc-500">{rotulo}</div>
    </div>
  );
}

export function quando(iso: string) {
  const d = new Date(iso);
  return isNaN(d.getTime()) ? iso : d.toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" });
}
