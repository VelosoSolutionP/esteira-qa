// Agregações do BI (puras): tudo sai das rodadas do portão e das execuções da CI.
import type { ExecucaoCI, RodadaBI } from "./github";

export const PERIODOS = { "7d": 7, "30d": 30, "90d": 90 } as const;
export type Periodo = keyof typeof PERIODOS;

export const nomeBarreira: Record<string, string> = {
  falha_sem_triagem: "Falha sem triagem",
  defeitos_critica: "Defeito crítico aberto",
  defeitos_alta: "Defeito alto aberto",
  defeitos_media: "Defeito médio aberto",
  defeitos_baixa: "Defeito baixo aberto",
  cobertura: "Cobertura de requisitos",
  aprovacao: "Aprovação abaixo do mínimo",
  nao_executados: "Cenário não executado",
  bloqueados: "Cenário bloqueado",
  sem_execucao: "Nenhum teste executado",
  integridade: "Registro adulterado",
};

const DIA = 86400000;

export function noPeriodo<T extends { em: string }>(xs: T[], dias: number, deslocar = 0) {
  const fim = Date.now() - deslocar * dias * DIA;
  const ini = fim - dias * DIA;
  return xs.filter((x) => {
    const t = Date.parse(x.em);
    return t > ini && t <= fim;
  });
}

export function porDia(rods: RodadaBI[], dias: number) {
  const mapa = new Map<string, { aprovado: number; barrado: number }>();
  const hoje = new Date();
  for (let i = dias - 1; i >= 0; i--) {
    const d = new Date(hoje.getTime() - i * DIA);
    mapa.set(chaveDia(d), { aprovado: 0, barrado: 0 });
  }
  for (const r of rods) {
    const k = chaveDia(new Date(r.em));
    const v = mapa.get(k);
    if (v) r.aprovado ? v.aprovado++ : v.barrado++;
  }
  return [...mapa].map(([dia, v]) => ({ dia, ...v }));
}

function chaveDia(d: Date) {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

export function motivos(rods: RodadaBI[]) {
  const c = new Map<string, number>();
  for (const r of rods) for (const b of r.barreiras ?? []) c.set(b.codigo, (c.get(b.codigo) ?? 0) + 1);
  return [...c].map(([codigo, n]) => ({ codigo, nome: nomeBarreira[codigo] ?? codigo, n })).sort((a, b) => b.n - a.n);
}

export function maisFalham(rods: RodadaBI[]) {
  const c = new Map<string, { n: number; repo: string }>();
  for (const r of rods)
    for (const f of r.falhas ?? []) {
      const k = `${r.repo}\u0000${f}`;
      c.set(k, { n: (c.get(k)?.n ?? 0) + 1, repo: r.repo });
    }
  return [...c].map(([k, v]) => ({ teste: k.split("\u0000")[1], repo: v.repo, n: v.n })).sort((a, b) => b.n - a.n);
}

export function defeitos(d: Record<string, number> | null | undefined) {
  return Object.values(d ?? {}).reduce((s, n) => s + n, 0);
}

export function taxa(rods: RodadaBI[]) {
  return rods.length ? (100 * rods.filter((r) => r.aprovado).length) / rods.length : null;
}

export function duracaoMedia(exs: ExecucaoCI[]) {
  const ds = exs.filter((e) => e.duracaoS > 0).map((e) => e.duracaoS);
  return ds.length ? ds.reduce((a, b) => a + b, 0) / ds.length : null;
}

export const curto = (repo: string) => repo.split("/")[1] ?? repo;

export function haQuanto(iso: string) {
  const s = (Date.now() - Date.parse(iso)) / 1000;
  if (s < 60) return "agora";
  if (s < 3600) return `há ${Math.floor(s / 60)} min`;
  if (s < 86400) return `há ${Math.floor(s / 3600)} h`;
  return `há ${Math.floor(s / 86400)} d`;
}

export const minutos = (s: number | null) => (s == null ? "—" : s < 90 ? `${Math.round(s)} s` : `${(s / 60).toFixed(1)} min`);
