// Peças do BI de saúde das esteiras. Estado nunca só por cor: ícone + rótulo (e dica ao passar o mouse).
import type { Saude } from "@/lib/github";

export const CATEGORIAS: { id: string; nome: string; dica: string }[] = [
  { id: "build", nome: "Build", dica: "compila, lint/typecheck e auditoria de dependências da stack" },
  { id: "testes", nome: "Testes", dica: "a suíte de cada stack, em Linux e Windows" },
  { id: "seguranca", nome: "Segurança", dica: "Trivy no repositório: dependências, segredos e configuração" },
  { id: "imagem", nome: "Imagem", dica: "build da imagem Docker + Trivy na imagem final" },
  { id: "promocao", nome: "Promoção", dica: "pe: nada pula dev → hml → main" },
  { id: "qa", nome: "QA", dica: "portão eqa: testes viram evidência e a política do qa.ini decide" },
  { id: "final", nome: "esteira-ok", dica: "o único check exigido: verde libera o merge" },
];

// cores por área do índice (ordem fixa; a cor segue a área)
export const AREAS: { id: string; nome: string; cor: string }[] = [
  { id: "seguranca", nome: "Segurança", cor: "#e76624" },
  { id: "esteira", nome: "Esteira", cor: "#338ced" },
  { id: "qa", nome: "QA", cor: "#00a888" },
  { id: "entrega", nome: "Entrega", cor: "#d28e05" },
];

const RISCO = {
  baixo: { rotulo: "baixo", icone: "✓", cls: "bg-ok/15 text-[#53c556] ring-ok/30" },
  moderado: { rotulo: "moderado", icone: "◐", cls: "bg-bl/15 text-[#e6b04a] ring-bl/30" },
  alto: { rotulo: "alto", icone: "▲", cls: "bg-s2/15 text-[#f29a6b] ring-s2/30" },
  critico: { rotulo: "crítico", icone: "✕", cls: "bg-ko/15 text-[#f07a7a] ring-ko/30" },
} as const;

export function SeloRisco({ risco }: { risco: Saude["risco"] }) {
  const r = RISCO[risco];
  return (
    <span className={`inline-flex items-center gap-1 whitespace-nowrap rounded-full px-2 py-0.5 text-[11px] font-semibold ring-1 ${r.cls}`}>
      {r.icone} {r.rotulo}
    </span>
  );
}

export function corIndice(i: number) {
  return i >= 85 ? "#53c556" : i >= 70 ? "#e6b04a" : i >= 50 ? "#f29a6b" : "#f07a7a";
}

/** Índice 0–100 como número + barra fina. */
export function Indice({ valor }: { valor: number }) {
  return (
    <div className="flex items-center gap-2.5" title={`Índice de saúde ${valor} de 100`}>
      <span className="num w-8 text-right text-base font-semibold" style={{ color: corIndice(valor) }}>{valor}</span>
      <span className="h-1.5 w-20 overflow-hidden rounded-full bg-placa2">
        <span className="block h-full rounded-full" style={{ width: `${valor}%`, background: corIndice(valor) }} />
      </span>
    </div>
  );
}

/** Uma célula da matriz etapa × esteira: junta os jobs da categoria (o pior manda). */
export function CelulaEtapa({ s, cat }: { s: Saude; cat: string }) {
  const js = s.etapas.filter((e) => e.categoria === cat);
  if (!s.workflow) return <span className="text-tinta3" title="sem esteira">·</span>;
  if (js.length === 0) return <span className="text-tinta3" title="a esteira não tem esta etapa">–</span>;
  const dica = js.map((j) => `${j.nome}: ${rotuloResultado(j.resultado)}`).join("\n");
  const pior = js.some((j) => j.resultado === "failure")
    ? "failure"
    : js.some((j) => !j.resultado)
      ? ""
      : js.every((j) => j.resultado === "skipped")
        ? "skipped"
        : js.some((j) => j.resultado === "cancelled")
          ? "cancelled"
          : "success";
  const falhos = js.filter((j) => j.resultado === "failure").length;
  const alvo = js.find((j) => j.resultado === "failure") ?? js[0];
  const m: Record<string, { i: string; c: string }> = {
    success: { i: "✓", c: "bg-ok/15 text-[#53c556]" },
    failure: { i: "✕", c: "bg-ko/20 text-[#f07a7a]" },
    skipped: { i: "–", c: "bg-placa2 text-tinta3" },
    cancelled: { i: "⊘", c: "bg-placa2 text-tinta2" },
    "": { i: "◌", c: "bg-s1/15 text-s1" },
  };
  const v = m[pior] ?? m.cancelled!;
  return (
    <a href={alvo?.url} target="_blank" rel="noreferrer" title={dica}
      className={`inline-flex h-7 min-w-9 items-center justify-center gap-0.5 rounded-lg px-1.5 text-xs font-bold transition hover:brightness-125 ${v.c}`}>
      {v.i}
      {falhos > 1 && <span className="num text-[10px]">{falhos}</span>}
    </a>
  );
}

export function rotuloResultado(r: string) {
  return ({ success: "passou", failure: "falhou", skipped: "não se aplica", cancelled: "cancelado", "": "rodando" } as Record<string, string>)[r] ?? r;
}

/** Barra horizontal empilhada dos pontos perdidos por área. */
export function BarraPerdas({ s, escala }: { s: Saude; escala: number }) {
  const por = AREAS.map((a) => ({ ...a, n: s.penalidades.filter((p) => p.area === a.id).reduce((t, p) => t + p.pontos, 0) }));
  const total = por.reduce((t, a) => t + a.n, 0);
  return (
    <div className="flex h-3 items-stretch gap-[2px]" style={{ width: `${Math.max(2, (100 * total) / Math.max(1, escala))}%` }}>
      {por.filter((a) => a.n > 0).map((a, i, arr) => (
        <span key={a.id} title={`${a.nome}: −${a.n}\n${s.penalidades.filter((p) => p.area === a.id).map((p) => `−${p.pontos} ${p.motivo}`).join("\n")}`}
          className={`block ${i === arr.length - 1 ? "rounded-r-[4px]" : ""}`} style={{ flex: a.n, background: a.cor }} />
      ))}
    </div>
  );
}

/** Vulnerabilidades: crítica + alta, barra horizontal na mesma escala para todas as esteiras. */
export function BarraVulns({ c, h, escala }: { c: number; h: number; escala: number }) {
  const w = (n: number) => `${(100 * n) / Math.max(1, escala)}%`;
  return (
    <div className="flex h-3 items-stretch gap-[2px]">
      {c > 0 && <span className="block" style={{ width: w(c), background: "#dc3c3d", minWidth: 4 }} title={`${c} crítica(s)`} />}
      {h > 0 && <span className="block rounded-r-[4px]" style={{ width: w(h), background: "#e76624", minWidth: 4 }} title={`${h} alta(s)`} />}
    </div>
  );
}

export function Medidor({ pct, rotulo, sub }: { pct: number | null; rotulo: string; sub?: React.ReactNode }) {
  const r = 34;
  const comp = 2 * Math.PI * r;
  const v = pct == null ? 0 : Math.max(0, Math.min(100, pct));
  const cor = pct == null ? "#5b6375" : corIndice(v);
  return (
    <div className="flex items-center gap-4">
      <svg viewBox="0 0 84 84" className="h-20 w-20 shrink-0 -rotate-90" role="img" aria-label={`${rotulo}: ${pct == null ? "sem dado" : `${v.toFixed(0)}%`}`}>
        <circle cx="42" cy="42" r={r} fill="none" stroke="#232836" strokeWidth="8" />
        <circle cx="42" cy="42" r={r} fill="none" stroke={cor} strokeWidth="8" strokeLinecap="round"
          strokeDasharray={`${(comp * v) / 100} ${comp}`} />
      </svg>
      <div>
        <div className="num text-2xl font-semibold leading-none" style={{ color: cor }}>{pct == null ? "—" : `${v.toFixed(0)}%`}</div>
        <div className="mt-1 text-xs font-semibold text-tinta">{rotulo}</div>
        {sub && <div className="mt-0.5 text-[11px] text-tinta3">{sub}</div>}
      </div>
    </div>
  );
}

// o que o portão de QA olha (códigos do eqa), em português
export const CRITERIOS_QA: { codigos: string[]; nome: string; o_que: string; tipo: "barra" | "avisa" | "politica" }[] = [
  { codigos: ["integridade"], nome: "Integridade da evidência", o_que: "registro encadeado por hash e evidências conferidas: resultado editado na mão barra", tipo: "barra" },
  { codigos: ["sem_execucao"], nome: "Teste executado de verdade", o_que: "pelo menos um cenário rodou e deixou evidência (log, relatório)", tipo: "politica" },
  { codigos: ["falha_sem_triagem"], nome: "Falha triada", o_que: "teste que falhou precisa virar achado classificado (defeito, ambiente, instável)", tipo: "politica" },
  { codigos: ["defeitos_critica", "defeitos_alta", "defeitos_media"], nome: "Defeitos abertos por severidade", o_que: "limite de defeitos críticos, altos e médios abertos (qa.ini)", tipo: "barra" },
  { codigos: ["aprovacao"], nome: "Aprovação mínima", o_que: "percentual de cenários aprovados acima do mínimo", tipo: "politica" },
  { codigos: ["cobertura"], nome: "Cobertura de requisitos", o_que: "requisitos do plano com cenário executado", tipo: "politica" },
  { codigos: ["nao_executados", "bloqueados"], nome: "Nada planejado ficou para trás", o_que: "cenário planejado e não executado, ou bloqueado por ambiente", tipo: "politica" },
  { codigos: ["riscos_altos"], nome: "Riscos altos testados", o_que: "todo risco alto do plano tem cenário executado", tipo: "avisa" },
  { codigos: ["instaveis"], nome: "Testes instáveis", o_que: "passou só na nova tentativa: aparece como aviso, nunca como verde limpo", tipo: "avisa" },
  { codigos: ["ausencia_rasa"], nome: "Prova de ausência", o_que: "\"não deve acontecer\" provado por mais de um caminho/configuração", tipo: "avisa" },
];
