import Link from "next/link";
import { api, nomeVeredito, pct } from "@/lib/api";
import { BarraStatus, Portao, quando } from "@/components/ui";

export const dynamic = "force-dynamic";

export default async function Projeto({ params }: { params: Promise<{ projeto: string }> }) {
  const { projeto } = await params;
  const nome = decodeURIComponent(projeto);
  const rodadas = await api.rodadas(nome);
  const historico = [...rodadas].reverse().slice(-30);
  return (
    <>
      <div className="mb-1 text-xs text-zinc-500">
        <Link href="/rodadas">Rodadas enviadas</Link> /
      </div>
      <h1 className="mb-6 text-xl font-semibold">{nome}</h1>

      {historico.length > 1 && (
        <section className="cartao mb-6 p-5">
          <h2 className="mb-3 text-xs font-semibold text-zinc-500">Aprovação nas últimas {historico.length} rodadas</h2>
          <div className="flex h-24 items-end gap-1">
            {historico.map((r) => (
              <Link
                key={r.id}
                href={`/p/${projeto}/r/${r.id}`}
                title={`${r.titulo}: ${pct(r.taxaAprovacao)} (${r.aprovado ? "aprovado" : "barrado"})`}
                className={`flex-1 rounded-t ${r.aprovado ? "bg-ok" : "bg-ko"} opacity-80 hover:opacity-100`}
                style={{ height: `${Math.max(4, r.taxaAprovacao ?? 0)}%` }}
              />
            ))}
          </div>
          <div className="mt-1 text-xs text-zinc-500">altura = passou ÷ executados; cor = decisão do portão</div>
        </section>
      )}

      <div className="cartao overflow-hidden">
        <table className="w-full">
          <thead className="text-left text-xs text-zinc-500">
            <tr className="border-b border-zinc-200 dark:border-zinc-800">
              <th className="p-3">Rodada</th>
              <th className="p-3">Branch · commit</th>
              <th className="p-3 w-48">Cenários</th>
              <th className="p-3">Aprovação</th>
              <th className="p-3">Veredito</th>
              <th className="p-3">Portão</th>
            </tr>
          </thead>
          <tbody>
            {rodadas.map((r) => (
              <tr key={r.id} className="border-b border-zinc-100 last:border-0 dark:border-zinc-800">
                <td className="p-3">
                  <Link href={`/p/${projeto}/r/${r.id}`} className="font-medium hover:underline">{r.titulo}</Link>
                  <div className="text-xs text-zinc-500">{quando(r.criadaEm)}</div>
                </td>
                <td className="p-3 font-mono text-xs">{r.branch ?? "—"} {r.commit ? `· ${r.commit.slice(0, 7)}` : ""}</td>
                <td className="p-3">
                  <BarraStatus porStatus={r.porStatus} />
                  <div className="mt-1 text-xs text-zinc-500">{r.cenarios}</div>
                </td>
                <td className="p-3 tabular-nums">{pct(r.taxaAprovacao)}</td>
                <td className="p-3">{nomeVeredito[r.veredito]}</td>
                <td className="p-3"><Portao aprovado={r.aprovado} integra={r.integra} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
