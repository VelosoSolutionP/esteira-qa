import Link from "next/link";

export function Tile({ rotulo, valor, sub, delta, destaque }: {
  rotulo: string;
  valor: React.ReactNode;
  sub?: React.ReactNode;
  delta?: { texto: string; bom: boolean | null } | null;
  destaque?: boolean;
}) {
  return (
    <div className={`cartao relative overflow-hidden p-5 ${destaque ? "ring-1 ring-s1/40" : ""}`}>
      {destaque && <div className="pointer-events-none absolute -right-10 -top-10 h-32 w-32 rounded-full bg-s1/20 blur-2xl" />}
      <div className="cartao-titulo">{rotulo}</div>
      <div className="num mt-3 text-[34px] font-semibold leading-none tracking-tight">{valor}</div>
      <div className="mt-2 flex items-center gap-2 text-xs text-tinta2">
        {delta && (
          <span className={`num rounded-md px-1.5 py-0.5 font-semibold ${delta.bom == null ? "bg-placa2 text-tinta2" : delta.bom ? "bg-ok/15 text-[#53c556]" : "bg-ko/15 text-[#f07a7a]"}`}>
            {delta.texto}
          </span>
        )}
        {sub}
      </div>
    </div>
  );
}

/** Estado do portão: ícone + rótulo, nunca só cor. */
export function Selo({ aprovado, pequeno }: { aprovado: boolean | null; pequeno?: boolean }) {
  const base = `inline-flex items-center gap-1 rounded-full font-semibold ${pequeno ? "px-2 py-0.5 text-[11px]" : "px-2.5 py-1 text-xs"}`;
  if (aprovado == null) return <span className={`${base} bg-placa2 text-tinta2`}>○ sem rodada</span>;
  return aprovado ? (
    <span className={`${base} bg-ok/15 text-[#53c556] ring-1 ring-ok/30`}>✓ aprovado</span>
  ) : (
    <span className={`${base} bg-ko/15 text-[#f07a7a] ring-1 ring-ko/30`}>✕ barrado</span>
  );
}

export function SeloCI({ conclusao, status }: { conclusao: string; status: string }) {
  if (status !== "completed") return <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-s4">◌ rodando</span>;
  if (conclusao === "success") return <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-[#53c556]">✓ verde</span>;
  if (conclusao === "failure") return <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-[#f07a7a]">✕ vermelha</span>;
  return <span className="text-[11px] text-tinta2">{conclusao || status}</span>;
}

/** Últimas rodadas como pontos (mais antiga à esquerda); forma também diferencia. */
export function Trilha({ itens }: { itens: { aprovado: boolean; titulo: string }[] }) {
  return (
    <span className="inline-flex items-center gap-[3px]" aria-label={`${itens.filter((i) => i.aprovado).length} de ${itens.length} aprovadas`}>
      {itens.map((i, k) => (
        <i key={k} title={i.titulo}
          className={i.aprovado ? "inline-block h-2.5 w-2.5 rounded-full bg-s1" : "inline-block h-2.5 w-2.5 rotate-45 rounded-[2px] bg-s2"} />
      ))}
    </span>
  );
}

export function Cartao({ titulo, acao, children, className = "" }: { titulo: string; acao?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <section className={`cartao p-5 ${className}`}>
      <div className="mb-4 flex items-center justify-between gap-3">
        <h2 className="cartao-titulo">{titulo}</h2>
        {acao}
      </div>
      {children}
    </section>
  );
}

export function Chips({ atual, opcoes, href }: { atual: string; opcoes: string[]; href: (o: string) => string }) {
  return (
    <div className="inline-flex rounded-xl border border-linha bg-placa p-1">
      {opcoes.map((o) => (
        <Link key={o} href={href(o)}
          className={`rounded-lg px-3 py-1 text-xs font-semibold transition ${o === atual ? "bg-s1 text-white" : "text-tinta2 hover:text-tinta"}`}>
          {o}
        </Link>
      ))}
    </div>
  );
}
