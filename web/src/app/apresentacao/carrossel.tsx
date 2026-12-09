"use client";
import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { Jornada, type EtapaJornada } from "@/components/jornada";

interface Item {
  repo: string;
  linguagem: string;
  indice: number;
  risco: string;
  verde: boolean;
  vulns: number;
  cenarios: number;
  aprovacao: number | null;
  tempo: number | null;
  etapas: EtapaJornada[];
}

const RISCO: Record<string, string> = { baixo: "✓ risco baixo", moderado: "◐ risco moderado", alto: "▲ risco alto", critico: "✕ risco crítico" };
const cor = (i: number) => (i >= 85 ? "#4ade80" : i >= 65 ? "#facc15" : i >= 45 ? "#fb923c" : "#f87171");
const min = (s: number | null) => (s == null ? "—" : s < 90 ? `${Math.round(s)} s` : `${(s / 60).toFixed(1).replace(".", ",")} min`);

export function Carrossel({ itens }: { itens: Item[] }) {
  const [i, setI] = useState(0);
  const [pausado, setPausado] = useState(false);
  const proximo = useCallback(() => setI((x) => (x + 1) % Math.max(1, itens.length)), [itens.length]);

  useEffect(() => {
    const t = (e: KeyboardEvent) => {
      if (e.key === "ArrowRight") setI((x) => (x + 1) % itens.length);
      if (e.key === "ArrowLeft") setI((x) => (x - 1 + itens.length) % itens.length);
      if (e.key === " ") setPausado((p) => !p);
    };
    window.addEventListener("keydown", t);
    return () => window.removeEventListener("keydown", t);
  }, [itens.length]);

  if (itens.length === 0) return <p className="text-tinta2">Nenhum repositório tem esteira ainda.</p>;
  const it = itens[i]!;
  return (
    <div className="fixed inset-0 z-50 overflow-auto bg-fundo px-8 py-6"
      style={{ background: "radial-gradient(1400px 700px at 85% -10%, rgb(51 140 237 / 0.18), transparent 60%), #080a0f" }}>
      <div className="mx-auto flex max-w-[1500px] flex-col gap-5">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <div className="text-xs font-semibold uppercase tracking-[0.2em] text-tinta3">Esteira QA · {i + 1} de {itens.length}</div>
            <h1 className="mt-1 text-5xl font-bold tracking-tight">{it.repo}</h1>
            <p className="mt-1 text-tinta2">{it.linguagem || "stack não informada"}</p>
          </div>
          <div className="flex flex-wrap gap-3">
            <Numero rotulo="índice de saúde" valor={String(it.indice)} cor={cor(it.indice)} sub={RISCO[it.risco] ?? it.risco} />
            <Numero rotulo="esteira agora" valor={it.verde ? "✓" : "✕"} cor={it.verde ? "#4ade80" : "#f87171"} sub={it.verde ? "verde" : "vermelha"} />
            <Numero rotulo="vulnerabilidades" valor={String(it.vulns)} cor={it.vulns ? "#fb923c" : "#4ade80"} sub="altas + críticas abertas" />
            <Numero rotulo="testes com evidência" valor={String(it.cenarios)} cor="#38bdf8" sub={it.aprovacao != null ? `${it.aprovacao.toFixed(0)}% aprovados` : "sem rodada"} />
            <Numero rotulo="tempo da esteira" valor={min(it.tempo)} cor="#e8eaf0" sub="do PR ao veredito" />
          </div>
        </header>

        <Jornada key={it.repo + (pausado ? "-p" : "")} etapas={it.etapas} titulo="Do PR à produção:" subtitulo="a última execução, etapa por etapa"
          aoTerminar={pausado || itens.length < 2 ? undefined : proximo} />

        <footer className="flex flex-wrap items-center justify-between gap-3 text-xs text-tinta3">
          <div className="flex flex-wrap gap-1.5">
            {itens.map((x, k) => (
              <button key={x.repo} onClick={() => setI(k)}
                className={`rounded-full px-3 py-1 font-semibold transition ${k === i ? "bg-s1 text-white" : "bg-placa2 text-tinta2 hover:text-tinta"}`}>
                {x.repo}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-4">
            <span>← → troca · espaço {pausado ? "retoma" : "pausa"} · F11 tela cheia</span>
            <Link href="/" className="rounded-lg border border-linha px-3 py-1 text-tinta2 hover:text-tinta">sair</Link>
          </div>
        </footer>
      </div>
    </div>
  );
}

function Numero({ rotulo, valor, cor, sub }: { rotulo: string; valor: string; cor: string; sub: string }) {
  return (
    <div className="min-w-[150px] rounded-2xl border border-linha bg-placa/80 px-4 py-3">
      <div className="text-[10px] font-semibold uppercase tracking-[0.16em] text-tinta3">{rotulo}</div>
      <div className="num mt-1 text-3xl font-bold leading-none" style={{ color: cor }}>{valor}</div>
      <div className="mt-1 text-[11px] text-tinta2">{sub}</div>
    </div>
  );
}
