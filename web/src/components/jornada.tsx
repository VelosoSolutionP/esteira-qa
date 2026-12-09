"use client";
// Jornada da esteira: as etapas do PR até a produção, numa estrada que acende etapa por etapa até onde a
// última execução chegou. Estado nunca só por cor: cada etapa traz ícone + rótulo (passou, falhou...).
import { useEffect, useRef, useState } from "react";

export type EstadoEtapa = "ok" | "falhou" | "rodando" | "pulou" | "sem";

export interface EtapaJornada {
  titulo: string;
  sub: string;
  icone: string; // glifo curto
  fase: 0 | 1 | 2 | 3;
  estado: EstadoEtapa;
  link?: string;
}

const FASES = [
  { nome: "Código", sub: "PR e build", cor: "#38bdf8" },
  { nome: "Testes", sub: "Linux e Windows", cor: "#4ade80" },
  { nome: "Segurança", sub: "código e imagens", cor: "#facc15" },
  { nome: "Entrega", sub: "QA, merge e produção", cor: "#f472b6" },
];

const ESTADO: Record<EstadoEtapa, { i: string; t: string; c: string }> = {
  ok: { i: "✓", t: "passou", c: "bg-ok/15 text-[#53c556]" },
  falhou: { i: "✕", t: "falhou", c: "bg-ko/20 text-[#f07a7a]" },
  rodando: { i: "◌", t: "rodando", c: "bg-s1/15 text-s1" },
  pulou: { i: "–", t: "não se aplica", c: "bg-placa2 text-tinta3" },
  sem: { i: "·", t: "sem dado", c: "bg-placa2 text-tinta3" },
};

const ESTRADA = "M 60 590 C 330 585, 380 520, 230 478 S 40 395, 190 345 S 400 285, 300 225 S 120 160, 250 112 S 390 60, 360 34";

export function Jornada({ etapas, titulo, destaque = "esteira", subtitulo, aoTerminar, fixo }: {
  etapas: EtapaJornada[];
  titulo: string;
  destaque?: string;
  subtitulo: string;
  fixo?: number; // congela numa etapa (quadros do GIF de divulgação)
  aoTerminar?: () => void; // chamado depois de uma volta completa (a apresentação passa para o próximo repositório)
}) {
  // até onde a esteira chegou: a primeira etapa que não passou (ou a última, se tudo passou)
  const parou = etapas.findIndex((e) => e.estado === "falhou" || e.estado === "rodando");
  const limite = parou === -1 ? etapas.length - 1 : parou;
  const [ativo, setAtivo] = useState(0);
  const [pontos, setPontos] = useState<{ x: number; y: number }[]>([]);
  const [compr, setCompr] = useState(0);
  const caminho = useRef<SVGPathElement>(null);
  const fim = useRef(aoTerminar);
  useEffect(() => {
    fim.current = aoTerminar;
  }, [aoTerminar]);

  useEffect(() => {
    const p = caminho.current;
    if (!p) return;
    const L = p.getTotalLength();
    setCompr(L);
    setPontos(etapas.map((_, i) => {
      const q = p.getPointAtLength((L * (i + 0.5)) / etapas.length);
      return { x: q.x, y: q.y };
    }));
  }, [etapas]);

  useEffect(() => {
    if (fixo != null) {
      setAtivo(Math.min(fixo, etapas.length - 1));
      return;
    }
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setAtivo(limite);
      return;
    }
    let i = 0;
    let pausa = 0;
    setAtivo(0);
    const t = setInterval(() => {
      if (i < limite) {
        i++;
        setAtivo(i);
      } else if (++pausa > 3) {
        if (fim.current) {
          fim.current();
          return;
        }
        i = 0;
        pausa = 0;
        setAtivo(0);
      }
    }, 1100);
    return () => clearInterval(t);
  }, [limite, fixo, etapas.length]);

  const atual = etapas[ativo];
  const corAtual = atual?.estado === "falhou" ? "#ef4444" : FASES[atual?.fase ?? 0]!.cor;
  const fracao = compr ? (ativo + 0.5) / etapas.length : 0;
  const chegou = parou === -1 && ativo === etapas.length - 1;

  return (
    <section className="cartao relative overflow-hidden p-6" style={{ background: "radial-gradient(1200px 600px at 80% 0%, rgb(51 140 237 / 0.14), transparent 60%), radial-gradient(900px 500px at 0% 100%, rgb(244 114 182 / 0.08), transparent 60%)" }}>
      <div className="mb-5 flex items-center gap-4">
        <span className="grid h-12 w-12 place-items-center rounded-2xl bg-gradient-to-br from-s1 to-[#f472b6] text-2xl shadow-[0_0_30px_-6px_rgb(51_140_237/0.8)]">🚀</span>
        <div>
          <h2 className="text-2xl font-bold tracking-tight">
            {titulo} <span className="bg-gradient-to-r from-[#38bdf8] to-[#818cf8] bg-clip-text italic text-transparent">{destaque}</span>
          </h2>
          <p className="text-sm italic text-tinta2">{subtitulo}</p>
        </div>
      </div>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        <ol className="space-y-2">
          {etapas.map((e, i) => {
            const f = FASES[e.fase]!;
            const on = i === ativo;
            const cor = e.estado === "falhou" && on ? "#ef4444" : f.cor;
            const est = ESTADO[e.estado];
            return (
              <li key={e.titulo} className="relative flex items-center gap-3">
                <span className={`absolute -left-1 text-xs font-black transition-opacity ${on ? "opacity-100" : "opacity-0"}`} style={{ color: cor }}>»</span>
                <span className="num ml-3 grid h-9 w-9 shrink-0 place-items-center rounded-full text-sm font-bold text-[#0b0d13]"
                  style={{ background: f.cor, boxShadow: on ? `0 0 18px ${cor}` : `0 0 0 3px ${f.cor}33` }}>{i + 1}</span>
                <a href={e.link} target={e.link ? "_blank" : undefined} rel="noreferrer"
                  className="flex min-w-0 flex-1 items-center gap-3 rounded-xl border px-3 py-2 transition-all duration-500"
                  style={{
                    borderColor: on ? cor : "#232836",
                    background: on ? `${cor}1f` : "rgb(17 20 27 / 0.7)",
                    boxShadow: on ? `0 0 0 1px ${cor}, 0 0 26px -4px ${cor}` : "none",
                  }}>
                  <span className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-placa2 text-base">{e.icone}</span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-semibold leading-tight">{e.titulo}</span>
                    <span className="block truncate text-xs text-tinta2">{e.sub}</span>
                  </span>
                  <span className={`shrink-0 rounded-md px-2 py-0.5 text-[11px] font-semibold ${est.c}`}>{est.i} {est.t}</span>
                </a>
              </li>
            );
          })}
        </ol>

        <div className="relative min-h-[420px]">
          <svg viewBox="0 0 420 620" className="h-full max-h-[600px] w-full" role="img"
            aria-label={`a esteira chegou até a etapa ${limite + 1}: ${etapas[limite]?.titulo} (${ESTADO[etapas[limite]?.estado ?? "sem"].t})`}>
            <defs>
              <filter id="brilho" x="-50%" y="-50%" width="200%" height="200%">
                <feGaussianBlur stdDeviation="5" result="b" />
                <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
              </filter>
              <linearGradient id="montanha" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" stopColor={chegou ? "#f472b6" : "#60a5fa"} />
                <stop offset="1" stopColor="#1e3a8a" />
              </linearGradient>
            </defs>
            {/* produção: a montanha com a bandeira */}
            <path d="M 300 70 L 345 18 L 372 46 L 388 30 L 420 78 Z" fill="url(#montanha)" opacity="0.85" />
            <line x1="345" y1="18" x2="345" y2="-6" stroke="#e8eaf0" strokeWidth="2" />
            <path d="M 345 -6 L 368 0 L 345 7 Z" fill={chegou ? "#f472b6" : "#facc15"} className={chegou ? "animate-pulse" : ""} />
            {/* estrada */}
            <path d={ESTRADA} fill="none" stroke="#151b2a" strokeWidth="30" strokeLinecap="round" />
            <path d={ESTRADA} fill="none" stroke="#2a3550" strokeWidth="30" strokeLinecap="round" strokeOpacity="0.35" />
            <path ref={caminho} d={ESTRADA} fill="none" stroke="#e8eaf0" strokeOpacity="0.35" strokeWidth="2" strokeDasharray="10 12" />
            {/* o trecho percorrido acende */}
            {compr > 0 && (
              <path d={ESTRADA} fill="none" stroke={corAtual} strokeWidth="5" strokeLinecap="round" filter="url(#brilho)"
                strokeDasharray={`${compr} ${compr}`} strokeDashoffset={compr * (1 - fracao)}
                style={{ transition: "stroke-dashoffset 1s ease, stroke 0.6s" }} />
            )}
            {pontos.map((p, i) => {
              const e = etapas[i]!;
              const passou = i <= ativo;
              const cor = e.estado === "falhou" ? "#ef4444" : FASES[e.fase]!.cor;
              return (
                <g key={i}>
                  <title>{`${i + 1}. ${e.titulo}: ${ESTADO[e.estado].t}`}</title>
                  <circle cx={p.x} cy={p.y} r={i === ativo ? 11 : 7} fill={passou ? cor : "#1f2638"} stroke={passou ? "#fff" : "#3a4560"}
                    strokeWidth={i === ativo ? 3 : 1.5} filter={i === ativo ? "url(#brilho)" : undefined} style={{ transition: "all 0.5s" }} />
                  {e.estado === "falhou" && passou && <text x={p.x} y={p.y + 4} textAnchor="middle" fontSize="10" fontWeight="900" fill="#fff">✕</text>}
                </g>
              );
            })}
          </svg>

          <div className="absolute left-0 top-0 rounded-2xl border border-linha bg-[#0b0d13]/85 p-4 backdrop-blur">
            {FASES.map((f) => (
              <div key={f.nome} className="flex items-center gap-3 py-1">
                <span className="h-4 w-4 rounded-full" style={{ background: f.cor, boxShadow: `0 0 10px ${f.cor}` }} />
                <span>
                  <span className="block text-sm font-semibold leading-tight">{f.nome}</span>
                  <span className="block text-[11px] text-tinta2">{f.sub}</span>
                </span>
              </div>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
