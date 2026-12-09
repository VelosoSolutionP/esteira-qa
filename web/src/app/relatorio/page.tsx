// Relatório da infraestrutura: o que a Esteira QA fez em cada repositório do cliente, para mostrar a ele.
import Link from "next/link";
import { gh, type PainelBI, type Saude } from "@/lib/github";
import { Cartao, Tile } from "@/components/bi";
import { Jornada } from "@/components/jornada";
import { jornadaDe } from "@/lib/jornada";
import { AREAS, CATEGORIAS, CRITERIOS_QA, CelulaEtapa, HistoricoVulns, Indice, Medidor, SeloRisco, rotuloResultado, tempo } from "@/components/saude";

export const dynamic = "force-dynamic";

const data = (iso?: string) => (iso ? new Date(iso).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" }) : "—");
const curto = (r: string) => r.split("/").pop() ?? r;

// cada ferramenta da esteira e o porquê dela
const FERRAMENTAS: { nome: string; etapa: string; porque: string }[] = [
  { nome: "GitHub Actions · GitLab CI · Azure Pipelines", etapa: "onde a esteira roda", porque: "a esteira mora no próprio repositório (um arquivo YAML versionado): o cliente não depende de servidor nosso" },
  { nome: "ZEST Pipeline", etapa: "build", porque: "gerador da base: compila, roda lint/typecheck e audita dependências com o padrão da VelosoSolution para cada stack" },
  { nome: "Runners Linux e Windows", etapa: "testes", porque: "o mesmo teste nos dois sistemas: bug que só aparece no Windows (caminho, quebra de linha, encoding) também barra" },
  { nome: "Trivy", etapa: "segurança e imagem", porque: "padrão de mercado e gratuito: acha dependência vulnerável, segredo no código e configuração insegura; barra só o que já tem correção publicada" },
  { nome: "Docker", etapa: "imagem", porque: "a imagem que vai para produção é construída e varrida antes do merge, não depois do deploy" },
  { nome: "pe (proibido-entrada)", etapa: "promoção", porque: "garante a ordem dev → hml → main: nada chega à produção sem passar pelos ambientes de teste" },
  { nome: "eqa (Esteira QA)", etapa: "portão de QA", porque: "transforma resultado de teste em evidência assinada (hash encadeado) e aplica a política do qa.ini" },
  { nome: "Regras de branch", etapa: "proteção", porque: "o merge só destrava com o check esteira-ok verde: ninguém pula a esteira, nem com pressa" },
];

const PASSOS_CRIACAO = [
  { t: "Leitura do repositório", d: "a fábrica baixa o código e detecta cada stack e onde ficam os testes (monorepo incluso)" },
  { t: "Montagem da esteira", d: "base do ZEST + testes em Linux e Windows + Trivy + imagens + pe + portão eqa + esteira-ok" },
  { t: "Entrega por PR", d: "nada muda no repositório: a esteira chega como PR e roda nela mesma antes do merge" },
  { t: "Merge e proteção", d: "depois do merge, dev/hml/main só recebem por PR com esteira-ok verde" },
  { t: "Corrigir", d: "o painel lê cada falha, explica e aplica o conserto no próprio PR, testado pela esteira" },
];

export default async function Relatorio({ searchParams }: { searchParams: Promise<{ repo?: string }> }) {
  const sp = await searchParams;
  let bi: PainelBI;
  try {
    bi = await gh.bi(false);
  } catch (e) {
    return <p className="text-tinta2">Não deu para ler os dados: {(e as Error).message}</p>;
  }
  const sd = (bi.saude ?? []).filter((x) => x.workflow).sort((a, b) => a.repo.localeCompare(b.repo));
  if (sd.length === 0) {
    return (
      <Cartao titulo="Relatório da infra">
        <p className="text-tinta2">Nenhum repositório tem esteira ainda. <Link className="text-s1 underline" href="/nova">Criar a primeira</Link>.</p>
      </Cartao>
    );
  }
  const s = sd.find((x) => x.repo === sp.repo) ?? sd[0]!;
  const rodadas = bi.rodadas.filter((r) => r.repo === s.repo);
  const execs = bi.execucoes.filter((e) => e.repo === s.repo);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-xs font-semibold uppercase tracking-widest text-tinta3">Relatório da infraestrutura</div>
          <h1 className="mt-1 text-3xl font-semibold tracking-tight">{curto(s.repo)}</h1>
          <p className="mt-1 text-tinta2">
            {s.linguagem || "stack não informada"} · {s.privado ? "privado" : "público"} · gerado em {data(bi.atualizadoEm)} ·{" "}
            <a className="text-s1 underline" href={s.url} target="_blank" rel="noreferrer">última execução</a>
          </p>
        </div>
        <nav className="flex flex-wrap gap-1.5" aria-label="repositório">
          {sd.map((x) => (
            <Link key={x.repo} href={`/relatorio?repo=${encodeURIComponent(x.repo)}`}
              className={`rounded-lg px-3 py-1.5 text-xs font-semibold ring-1 ring-linha transition ${x.repo === s.repo ? "bg-s1 text-white ring-s1" : "text-tinta2 hover:text-tinta"}`}>
              {curto(x.repo)}
            </Link>
          ))}
        </nav>
      </header>

      <Jornada etapas={jornadaDe(s)} titulo="Do PR à produção:" subtitulo={`a última execução de ${curto(s.repo)}, etapa por etapa`} />

      {/* 1. Resumo */}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="cartao flex items-center gap-5 p-5">
          <Indice valor={s.indice} />
          <div>
            <div className="cartao-titulo">Índice de saúde</div>
            <div className="mt-2"><SeloRisco risco={s.risco} /></div>
            <div className="mt-1 text-[11px] text-tinta3">0 a 100; perde ponto por falha, vulnerabilidade, deploy e QA</div>
          </div>
        </div>
        <Tile rotulo="Esteira agora" valor={s.rodando ? "◌ rodando" : s.verde ? "✓ verde" : "✕ vermelha"} sub={`branch ${s.branch} · ${data(s.em)}`} />
        <Tile rotulo="Execuções da esteira" valor={s.execucoes} sub={s.taxaVerde != null ? `${s.taxaVerde.toFixed(0)}% verdes` : "sem execução concluída"} />
        <Tile rotulo="Correções feitas pelo sistema" valor={s.feitas?.length ?? s.correcoes} sub={`${s.horasMaquina.toFixed(1).replace(".", ",")} h de máquina rodando a esteira`} />
      </div>

      {/* 2. Erros atuais */}
      <Cartao titulo="Erros atuais e o que custam no índice">
        <div className="mb-4 flex flex-wrap gap-3">
          {CATEGORIAS.map((c) => (
            <div key={c.id} className="flex items-center gap-2 rounded-xl bg-placa2/60 px-3 py-2" title={c.dica}>
              <CelulaEtapa s={s} cat={c.id} />
              <span className="text-xs text-tinta2">{c.nome}</span>
            </div>
          ))}
        </div>
        {s.penalidades.length === 0 ? (
          <p className="text-[#53c556]">✓ Nenhum ponto perdido: a esteira está limpa.</p>
        ) : (
          <table className="w-full text-left text-xs">
            <thead className="text-tinta3"><tr><th className="py-1.5">Área</th><th>Motivo</th><th className="text-right">Pontos</th></tr></thead>
            <tbody>
              {s.penalidades.map((p, i) => {
                const a = AREAS.find((x) => x.id === p.area);
                return (
                  <tr key={i} className="border-t border-linha">
                    <td className="py-2"><span className="mr-2 inline-block h-2.5 w-2.5 rounded-sm" style={{ background: a?.cor }} />{a?.nome ?? p.area}</td>
                    <td className="text-tinta2">{p.motivo}</td>
                    <td className="num text-right font-semibold text-tinta">−{p.pontos}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
        <div className="mt-4 flex flex-wrap gap-2 text-xs">
          {s.etapas.filter((e) => e.resultado === "failure").map((e) => (
            <a key={e.nome} href={e.url} target="_blank" rel="noreferrer" className="rounded-lg bg-ko/15 px-2.5 py-1 text-[#f07a7a] hover:brightness-125">✕ {e.nome}</a>
          ))}
          {!s.verde && !s.rodando && (
            <Link href={`/corrigir?repo=${encodeURIComponent(s.repo)}`} className="rounded-lg bg-s1 px-3 py-1 font-semibold text-white">Abrir no Corrigir →</Link>
          )}
        </div>
      </Cartao>

      <div className="grid gap-6 xl:grid-cols-2">
        {/* 3. Segurança */}
        <Cartao titulo="Nível de segurança">
          <div className="grid gap-5 sm:grid-cols-2">
            <Medidor pct={s.seguranca.pctVerde} rotulo="verificações de segurança verdes"
              sub={`${s.seguranca.verdes} de ${s.seguranca.verificacoes} (repositório + imagens)`} />
            <div className="flex items-center gap-6">
              <div><div className="num text-3xl font-semibold text-[#f07a7a]">{s.seguranca.criticas}</div><div className="text-xs text-tinta2">✕ críticas</div></div>
              <div><div className="num text-3xl font-semibold text-[#f29a6b]">{s.seguranca.altas}</div><div className="text-xs text-tinta2">▲ altas</div></div>
            </div>
          </div>
          {s.seguranca.fontes.length > 0 ? (
            <table className="mt-4 w-full text-left text-xs">
              <thead className="text-tinta3"><tr><th className="py-1.5">Onde</th><th>Origem</th><th className="text-right">Críticas</th><th className="text-right">Altas</th></tr></thead>
              <tbody>
                {s.seguranca.fontes.map((f, i) => (
                  <tr key={i} className="border-t border-linha">
                    <td className="py-2"><a className="hover:underline" href={f.url} target="_blank" rel="noreferrer">{f.onde}</a></td>
                    <td className="text-tinta2">{f.origem || f.tipo}</td>
                    <td className="num text-right">{f.criticas}</td>
                    <td className="num text-right">{f.altas}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <p className="mt-4 text-[#53c556]">✓ Nenhuma vulnerabilidade alta ou crítica com correção disponível.</p>
          )}
        </Cartao>

        {/* 4. Proteção */}
        <Cartao titulo="Proteção do repositório">
          <div className={`mb-4 rounded-xl px-4 py-3 text-sm font-semibold ${s.protecao?.travado ? "bg-ok/15 text-[#53c556]" : "bg-bl/15 text-[#e6b04a]"}`}>
            {s.protecao?.travado ? "✓ Merge travado: só entra por PR com esteira-ok verde" : "! Merge ainda não travado"}
          </div>
          {!s.protecao?.travado && s.privado && (
            <p className="mb-3 text-xs text-tinta2">Repositório privado no plano gratuito do GitHub não aceita regra de branch: a esteira roda e mostra verde/vermelho, mas o botão de merge não trava (GitHub Pro, Team ou repositório público resolvem).</p>
          )}
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-xs">
            <dt className="text-tinta3">Ambientes</dt>
            <dd>{(s.protecao?.branches ?? []).length ? s.protecao.branches.join(" → ") : "—"}</dd>
            <dt className="text-tinta3">Regras ativas</dt>
            <dd>{(s.protecao?.regras ?? []).length ? s.protecao.regras.join(", ") : "nenhuma"}</dd>
            <dt className="text-tinta3">Sem force push</dt>
            <dd>{s.protecao?.travado ? "✓ sim" : "—"}</dd>
            <dt className="text-tinta3">Ordem dev → hml → main</dt>
            <dd>✓ conferida pelo pe em todo PR</dd>
          </dl>
        </Cartao>
      </div>

      {/* 5. Corrigidos */}
      <Cartao titulo="Corrigido pelo sistema">
        {(s.feitas ?? []).length === 0 ? (
          <p className="text-tinta2">Nenhuma correção automática foi necessária ainda.</p>
        ) : (
          <ol className="relative space-y-4 border-l border-linha pl-5">
            {s.feitas.map((f) => (
              <li key={f.sha}>
                <span className="absolute -left-[5px] mt-1.5 h-2.5 w-2.5 rounded-full bg-ok" />
                <div className="flex flex-wrap items-baseline gap-x-3">
                  <a href={f.url} target="_blank" rel="noreferrer" className="font-semibold hover:underline">{f.titulo}</a>
                  <span className="num text-[11px] text-tinta3">{f.sha.slice(0, 7)} · {data(f.em)}</span>
                </div>
                {f.corpo && <p className="mt-1 whitespace-pre-line text-xs text-tinta2">{f.corpo.replace(/\*\*|`/g, "").slice(0, 400)}</p>}
              </li>
            ))}
          </ol>
        )}
      </Cartao>

      <div className="grid gap-6 xl:grid-cols-2">
        {/* 6. Histórico */}
        <Cartao titulo="Histórico">
          <div className="mb-2 text-xs text-tinta2">Vulnerabilidades por execução (mais antiga à esquerda; verde = zerada)</div>
          {s.historico.length ? (
            <div className="overflow-x-auto pb-2">
              <HistoricoVulns pontos={s.historico} escala={Math.max(1, ...s.historico.map((p) => p.criticas + p.altas))} />
            </div>
          ) : <p className="text-tinta3">sem histórico</p>}
          <table className="mt-4 w-full text-left text-xs">
            <thead className="text-tinta3"><tr><th className="py-1.5">Quando</th><th>Branch</th><th>Resultado</th><th className="text-right">Duração</th></tr></thead>
            <tbody>
              {execs.slice(0, 10).map((e) => (
                <tr key={e.id} className="border-t border-linha">
                  <td className="py-2"><a className="hover:underline" href={e.url} target="_blank" rel="noreferrer">{data(e.em)}</a></td>
                  <td className="text-tinta2">{e.branch}</td>
                  <td>{e.status !== "completed" ? "◌ rodando" : e.conclusao === "success" ? "✓ verde" : `✕ ${rotuloResultado(e.conclusao)}`}</td>
                  <td className="num text-right">{e.duracaoS > 86400 ? "—" : tempo(e.duracaoS)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Cartao>

        {/* 7. Tempos */}
        <Cartao titulo="Quanto tempo a esteira leva">
          <Tempos t={s.tempos} />
          <p className="mt-4 text-xs text-tinta3">As etapas rodam em paralelo: o total é o tempo do PR até o veredito, não a soma.</p>
        </Cartao>
      </div>

      {/* 8. QA */}
      <Cartao titulo="Portão de QA: o que ele olha">
        {s.qa ? (
          <div className="mb-5 grid gap-4 sm:grid-cols-4">
            <Tile rotulo="Último veredito" valor={s.qa.aprovado ? "✓ aprovado" : "✕ barrado"} />
            <Tile rotulo="Cenários" valor={s.qa.cenarios} sub={s.qa.aprovacao != null ? `${s.qa.aprovacao.toFixed(0)}% aprovados` : undefined} />
            <Tile rotulo="Defeitos abertos" valor={s.qa.defeitos} sub={`${s.qa.semTriagem} sem triagem`} />
            <Tile rotulo="Instáveis" valor={s.qa.instaveis} sub="passaram só na nova tentativa" />
          </div>
        ) : <p className="mb-4 text-tinta3">O portão ainda não rodou neste repositório.</p>}
        {s.qa && s.qa.barreiras.length > 0 && (
          <ul className="mb-4 space-y-1 text-xs text-[#f07a7a]">{s.qa.barreiras.map((b, i) => <li key={i}>✕ {b}</li>)}</ul>
        )}
        <table className="w-full text-left text-xs">
          <thead className="text-tinta3"><tr><th className="py-1.5">Critério</th><th>O que confere</th><th>Efeito</th></tr></thead>
          <tbody>
            {CRITERIOS_QA.map((c) => (
              <tr key={c.nome} className="border-t border-linha">
                <td className="py-2 font-semibold">{c.nome}</td>
                <td className="text-tinta2">{c.o_que}</td>
                <td>{c.tipo === "barra" ? "✕ barra" : c.tipo === "avisa" ? "! avisa" : "⚙ conforme qa.ini"}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {rodadas.length > 0 && <p className="mt-3 text-xs text-tinta3">{rodadas.length} rodada(s) do portão registradas com evidência.</p>}
      </Cartao>

      <div className="grid gap-6 xl:grid-cols-2">
        {/* 9. Stack */}
        <Cartao titulo="O que usamos e por quê">
          <ul className="space-y-3">
            {FERRAMENTAS.map((f) => (
              <li key={f.nome}>
                <div className="flex flex-wrap items-baseline gap-2"><span className="font-semibold">{f.nome}</span><span className="rounded bg-placa2 px-1.5 text-[10px] uppercase tracking-wide text-tinta3">{f.etapa}</span></div>
                <p className="text-xs text-tinta2">{f.porque}</p>
              </li>
            ))}
          </ul>
        </Cartao>

        {/* 10. Criação */}
        <Cartao titulo="Como a esteira foi criada">
          <ol className="space-y-3">
            {PASSOS_CRIACAO.map((p, i) => (
              <li key={p.t} className="flex gap-3">
                <span className="num grid h-6 w-6 shrink-0 place-items-center rounded-full bg-s1/20 text-xs font-bold text-s1">{i + 1}</span>
                <div><div className="font-semibold">{p.t}</div><p className="text-xs text-tinta2">{p.d}</p></div>
              </li>
            ))}
          </ol>
          {s.criacao ? (
            <div className="mt-5 rounded-xl bg-placa2/60 p-4 text-xs">
              <a className="font-semibold text-s1 hover:underline" href={s.criacao.url} target="_blank" rel="noreferrer">PR #{s.criacao.pr} da esteira</a>
              <div className="mt-1 text-tinta2">
                aberto {data(s.criacao.aberto)}
                {s.criacao.mesclado ? ` · merge ${data(s.criacao.mesclado)} (${tempo((Date.parse(s.criacao.mesclado) - Date.parse(s.criacao.aberto)) / 1000)} do PR ao merge)` : ` · ${s.criacao.estado}`}
              </div>
            </div>
          ) : <p className="mt-4 text-xs text-tinta3">Esteira criada fora da fábrica (sem PR da esteira-qa).</p>}
        </Cartao>
      </div>
    </div>
  );
}

const NOMES_TEMPO: Record<string, string> = { build: "Build", testes: "Testes", seguranca: "Segurança", imagem: "Imagem", promocao: "Promoção", qa: "Portão de QA", final: "esteira-ok" };

function Tempos({ t }: { t: Saude["tempos"] }) {
  if (!t || Object.keys(t).length === 0) return <p className="text-tinta3">Sem execução concluída para medir.</p>;
  const itens = Object.entries(t).filter(([k]) => k !== "total").sort((a, b) => b[1] - a[1]);
  const max = Math.max(1, ...itens.map(([, v]) => v));
  return (
    <div>
      <div className="mb-4 flex items-baseline gap-2">
        <span className="num text-4xl font-semibold">{tempo(t.total)}</span>
        <span className="text-xs text-tinta2">da abertura do PR ao veredito (última execução)</span>
      </div>
      <ul className="space-y-2">
        {itens.map(([k, v]) => (
          <li key={k} className="grid grid-cols-[110px_1fr_64px] items-center gap-3 text-xs">
            <span className="text-tinta2">{NOMES_TEMPO[k] ?? k}</span>
            <span className="h-3 rounded-r-[4px] bg-s1" style={{ width: `${Math.max(2, (100 * v) / max)}%` }} title={`${NOMES_TEMPO[k] ?? k}: ${tempo(v)}`} />
            <span className="num text-right">{tempo(v)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}
