// Apresentação: a jornada da esteira em tela cheia, girando por todos os repositórios.
import { gh, type PainelBI } from "@/lib/github";
import { jornadaDe } from "@/lib/jornada";
import { Carrossel } from "./carrossel";

export const dynamic = "force-dynamic";

export default async function Apresentacao() {
  let bi: PainelBI;
  try {
    bi = await gh.bi(false);
  } catch (e) {
    return <p className="text-tinta2">Não deu para ler os dados: {(e as Error).message}</p>;
  }
  const itens = (bi.saude ?? [])
    .filter((s) => s.workflow)
    .sort((a, b) => a.repo.localeCompare(b.repo))
    .map((s) => ({
      repo: s.repo.split("/").pop() ?? s.repo,
      linguagem: s.linguagem,
      indice: s.indice,
      risco: s.risco,
      verde: s.verde,
      vulns: s.seguranca.criticas + s.seguranca.altas,
      cenarios: s.qa?.cenarios ?? 0,
      aprovacao: s.qa?.aprovacao ?? null,
      tempo: s.tempos?.total ?? null,
      etapas: jornadaDe(s),
    }));
  return <Carrossel itens={itens} />;
}
