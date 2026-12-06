"use client";

// Gráficos do BI em SVG puro: marcas finas, grade discreta, uma escala só, dica ao passar o mouse.
// Cores: s1 azul = aprovado, s2 laranja = barrado (par validado para daltonismo); nunca só a cor:
// legenda com rótulo e a dica escrevem o significado.
import { useMemo, useRef, useState } from "react";

const COR = { s1: "#338ced", s2: "#e76624", s3: "#00a888", s4: "#d28e05", grade: "#232836", eixo: "#3a4152", tinta2: "#8b93a7" };

function Dica({ x, y, largura, children }: { x: number; y: number; largura: number; children: React.ReactNode }) {
  const esquerda = x > largura * 0.62;
  return (
    <div
      className="pointer-events-none absolute z-10 min-w-40 rounded-xl border border-linha bg-[#0d1016]/95 px-3 py-2 text-xs shadow-2xl backdrop-blur"
      style={{ left: esquerda ? undefined : x + 14, right: esquerda ? largura - x + 14 : undefined, top: Math.max(0, y - 10) }}
    >
      {children}
    </div>
  );
}

export function Legenda({ itens }: { itens: { nome: string; cor: string }[] }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-tinta2">
      {itens.map((i) => (
        <span key={i.nome} className="inline-flex items-center gap-1.5">
          <i className="inline-block h-2.5 w-2.5 rounded-[3px]" style={{ background: i.cor }} />
          {i.nome}
        </span>
      ))}
    </div>
  );
}

function ticks(max: number) {
  if (max <= 4) return Array.from({ length: max + 1 }, (_, i) => i);
  const passo = Math.ceil(max / 4);
  return [0, passo, passo * 2, passo * 3, passo * 4];
}

export interface Dia {
  dia: string; // AAAA-MM-DD
  aprovado: number;
  barrado: number;
}

const rotuloDia = (d: string) => {
  const [, m, dd] = d.split("-");
  return `${dd}/${m}`;
};

/** Rodadas do portão por dia, empilhadas (aprovado embaixo, barrado em cima). */
export function RodadasPorDia({ dias, altura = 220 }: { dias: Dia[]; altura?: number }) {
  const largura = 760;
  const m = { t: 10, r: 8, b: 26, l: 30 };
  const [ativo, setAtivo] = useState<number | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const cw = box.current?.clientWidth ?? largura;
  const max = Math.max(1, ...dias.map((d) => d.aprovado + d.barrado));
  const ys = ticks(max);
  const topo = ys[ys.length - 1] ?? 1;
  const w = (largura - m.l - m.r) / Math.max(1, dias.length);
  const bw = Math.max(3, Math.min(26, w - 4));
  const y = (v: number) => m.t + (altura - m.t - m.b) * (1 - v / topo);
  const cada = Math.ceil(dias.length / 10);
  return (
    <div ref={box} className="relative">
      <svg viewBox={`0 0 ${largura} ${altura}`} className="w-full" role="img" aria-label="Rodadas do portão por dia: aprovadas e barradas">
        {ys.map((t) => (
          <g key={t}>
            <line x1={m.l} x2={largura - m.r} y1={y(t)} y2={y(t)} stroke={t === 0 ? COR.eixo : COR.grade} strokeWidth={1} />
            <text x={m.l - 8} y={y(t) + 3.5} textAnchor="end" fontSize={10} fill={COR.tinta2} className="num">{t}</text>
          </g>
        ))}
        {dias.map((d, i) => {
          const cx = m.l + w * i + w / 2;
          const x = cx - bw / 2;
          const hA = y(0) - y(d.aprovado);
          const hB = y(0) - y(d.barrado);
          const apagado = ativo !== null && ativo !== i;
          return (
            <g key={d.dia} opacity={apagado ? 0.35 : 1} style={{ transition: "opacity .15s" }}>
              {d.aprovado > 0 && <path d={barra(x, y(d.aprovado), bw, hA, d.barrado === 0)} fill={COR.s1} />}
              {d.barrado > 0 && (
                <path d={barra(x, y(d.aprovado + d.barrado), bw, Math.max(0, hB - (d.aprovado > 0 ? 2 : 0)), true)} fill={COR.s2} />
              )}
              {i % cada === 0 && (
                <text x={cx} y={altura - 8} textAnchor="middle" fontSize={10} fill={COR.tinta2}>{rotuloDia(d.dia)}</text>
              )}
              <rect x={m.l + w * i} y={m.t} width={w} height={altura - m.t - m.b} fill="transparent"
                onMouseEnter={() => setAtivo(i)} onMouseLeave={() => setAtivo(null)} />
            </g>
          );
        })}
      </svg>
      {ativo !== null && dias[ativo] && (
        <Dica x={((m.l + w * ativo + w / 2) / largura) * cw} y={20} largura={cw}>
          <div className="mb-1 font-semibold text-tinta">{rotuloDia(dias[ativo].dia)}</div>
          <Linha cor={COR.s1} nome="Aprovadas" valor={dias[ativo].aprovado} />
          <Linha cor={COR.s2} nome="Barradas" valor={dias[ativo].barrado} />
        </Dica>
      )}
    </div>
  );
}

function Linha({ cor, nome, valor }: { cor: string; nome: string; valor: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-6 py-0.5">
      <span className="inline-flex items-center gap-1.5 text-tinta2">
        <i className="inline-block h-2 w-2 rounded-[2px]" style={{ background: cor }} />
        {nome}
      </span>
      <span className="num font-semibold text-tinta">{valor}</span>
    </div>
  );
}

// barra com cantos de 4px só na ponta de dados (topo), base reta na linha de base
function barra(x: number, y: number, w: number, h: number, arredonda: boolean) {
  if (h <= 0) return "";
  const r = arredonda ? Math.min(4, w / 2, h) : 0;
  return `M${x},${y + h} V${y + r} Q${x},${y} ${x + r},${y} H${x + w - r} Q${x + w},${y} ${x + w},${y + r} V${y + h} Z`;
}

export interface Serie {
  nome: string;
  cor: string;
  pontos: { t: number; v: number; rotulo?: string }[];
}

/** Linhas no tempo, escala 0–100%. Dica com cruz vertical no ponto mais próximo. */
export function LinhasPct({ series, altura = 220 }: { series: Serie[]; altura?: number }) {
  const largura = 760;
  const m = { t: 12, r: 12, b: 26, l: 38 };
  const box = useRef<HTMLDivElement>(null);
  const [cursor, setCursor] = useState<number | null>(null);
  const todos = useMemo(() => series.flatMap((s) => s.pontos.map((p) => p.t)), [series]);
  if (!todos.length) return <Vazio texto="Sem rodadas no período." />;
  const t0 = Math.min(...todos);
  const t1 = Math.max(...todos, t0 + 1);
  const x = (t: number) => m.l + ((largura - m.l - m.r) * (t - t0)) / (t1 - t0);
  // escala acompanha os dados (linha, não barra: não precisa partir do zero), em passos de 10 p.p.
  const vmin = Math.min(...series.flatMap((s) => s.pontos.map((p) => p.v)));
  const piso = Math.max(0, Math.min(90, Math.floor((vmin - 2) / 10) * 10));
  const y = (v: number) => m.t + (altura - m.t - m.b) * (1 - (v - piso) / (100 - piso));
  const marcasY = [0, 1, 2, 3, 4].map((i) => piso + ((100 - piso) * i) / 4);
  // período curto (menos de 2 dias): o eixo mostra a hora, senão todas as marcas teriam a mesma data
  const curto = t1 - t0 < 2 * 86400000;
  const fmt = (t: number) =>
    curto
      ? new Date(t).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })
      : new Date(t).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" });
  const marcas = Array.from({ length: 6 }, (_, i) => t0 + ((t1 - t0) * i) / 5);
  const mover = (e: React.MouseEvent) => {
    const r = box.current?.getBoundingClientRect();
    if (!r) return;
    const px = ((e.clientX - r.left) / r.width) * largura;
    const t = t0 + ((px - m.l) / (largura - m.l - m.r)) * (t1 - t0);
    let melhor = todos[0] ?? t0;
    for (const c of todos) if (Math.abs(c - t) < Math.abs(melhor - t)) melhor = c;
    setCursor(melhor);
  };
  return (
    <div ref={box} className="relative" onMouseMove={mover} onMouseLeave={() => setCursor(null)}>
      <svg viewBox={`0 0 ${largura} ${altura}`} className="w-full" role="img" aria-label="Aprovação de cenários por rodada">
        {marcasY.map((v) => (
          <g key={v}>
            <line x1={m.l} x2={largura - m.r} y1={y(v)} y2={y(v)} stroke={v === piso ? COR.eixo : COR.grade} />
            <text x={m.l - 8} y={y(v) + 3.5} textAnchor="end" fontSize={10} fill={COR.tinta2} className="num">{Number.isInteger(v) ? v : v.toFixed(1)}%</text>
          </g>
        ))}
        {marcas.map((t) => (
          <text key={t} x={x(t)} y={altura - 8} textAnchor="middle" fontSize={10} fill={COR.tinta2}>{fmt(t)}</text>
        ))}
        {series.map((s) => {
          const ps = [...s.pontos].sort((a, b) => a.t - b.t);
          const d = ps.map((p, i) => `${i ? "L" : "M"}${x(p.t)},${y(p.v)}`).join(" ");
          return (
            <g key={s.nome}>
              <path d={d} fill="none" stroke={s.cor} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
              {ps.length <= 40 &&
                ps.map((p) => <circle key={p.t} cx={x(p.t)} cy={y(p.v)} r={4} fill={s.cor} stroke="#11141b" strokeWidth={2} />)}
            </g>
          );
        })}
        {cursor !== null && <line x1={x(cursor)} x2={x(cursor)} y1={m.t} y2={altura - m.b} stroke={COR.tinta2} strokeDasharray="3 3" />}
      </svg>
      {cursor !== null && (
        <Dica x={(x(cursor) / largura) * (box.current?.clientWidth ?? largura)} y={10} largura={box.current?.clientWidth ?? largura}>
          <div className="mb-1 font-semibold text-tinta">{new Date(cursor).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</div>
          {series.map((s) => {
            const p = s.pontos.find((q) => q.t === cursor);
            return p ? <Linha key={s.nome} cor={s.cor} nome={p.rotulo ? `${s.nome} · ${p.rotulo}` : s.nome} valor={`${p.v.toFixed(1)}%`} /> : null;
          })}
        </Dica>
      )}
    </div>
  );
}

export function Vazio({ texto }: { texto: string }) {
  return <div className="grid h-40 place-items-center rounded-xl border border-dashed border-linha text-sm text-tinta3">{texto}</div>;
}
