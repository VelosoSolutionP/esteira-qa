import Link from "next/link";
import { api, nomeVeredito, pct } from "@/lib/api";
import { BarraStatus, Portao, quando } from "@/components/ui";

export const dynamic = "force-dynamic";

export default async function Inicio() {
  const projetos = await api.projetos();
  return (
    <>
      <h1 className="mb-6 text-xl font-semibold">Rodadas enviadas (eqa enviar)</h1>
      {projetos.length === 0 && (
        <p className="text-zinc-500">
          Nenhuma rodada recebida ainda. Na CI: <code>eqa enviar --painel URL</code>.
        </p>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        {projetos.map((p) => (
          <Link key={p.nome} href={`/p/${encodeURIComponent(p.nome)}`} className="cartao block p-5 hover:border-zinc-400">
            <div className="flex items-center justify-between">
              <span className="font-semibold">{p.nome}</span>
              {p.ultima && <Portao aprovado={p.ultima.aprovado} integra={p.ultima.integra} />}
            </div>
            {p.ultima ? (
              <>
                <div className="mt-1 text-xs text-zinc-500">
                  {p.ultima.titulo} · {quando(p.ultima.criadaEm)} · {nomeVeredito[p.ultima.veredito]}
                </div>
                <div className="mt-3">
                  <BarraStatus porStatus={p.ultima.porStatus} />
                </div>
                <div className="mt-2 text-xs text-zinc-500">
                  {p.ultima.cenarios} cenários · aprovação {pct(p.ultima.taxaAprovacao)} · {p.rodadas} rodada(s)
                </div>
              </>
            ) : (
              <div className="mt-1 text-xs text-zinc-500">sem rodadas</div>
            )}
          </Link>
        ))}
      </div>
    </>
  );
}
