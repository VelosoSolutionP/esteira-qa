// Peça de divulgação (quadrada, para post/GIF): a jornada da esteira com todas as etapas, do PR à produção.
import { Jornada, type EtapaJornada } from "@/components/jornada";

const ETAPAS: EtapaJornada[] = [
  { titulo: "Pull request", sub: "a mudança entra por PR, nunca direto", icone: "⑂", fase: 0, estado: "ok" },
  { titulo: "Build", sub: "compila, lint e dependências", icone: "⚙", fase: 0, estado: "ok" },
  { titulo: "Testes no Linux", sub: "a suíte de cada stack", icone: "🐧", fase: 1, estado: "ok" },
  { titulo: "Testes no Windows", sub: "o mesmo teste, outro sistema", icone: "⊞", fase: 1, estado: "ok" },
  { titulo: "Segurança do código", sub: "dependências, segredos, config", icone: "🛡", fase: 2, estado: "ok" },
  { titulo: "Imagens Docker", sub: "build + varredura da imagem final", icone: "🐳", fase: 2, estado: "ok" },
  { titulo: "Promoção", sub: "nada pula dev → hml → main", icone: "⇅", fase: 3, estado: "ok" },
  { titulo: "Portão de QA", sub: "testes viram evidência assinada", icone: "✔", fase: 3, estado: "ok" },
  { titulo: "esteira-ok", sub: "verde = merge liberado", icone: "🔓", fase: 3, estado: "ok" },
  { titulo: "Produção", sub: "só chega o que passou por tudo", icone: "🏁", fase: 3, estado: "ok" },
];

export default async function Divulgacao({ searchParams }: { searchParams: Promise<{ passo?: string }> }) {
  const sp = await searchParams;
  const fixo = sp.passo != null ? Number(sp.passo) : undefined;
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-fundo">
      <div id="peca" className="flex h-[1080px] w-[1080px] flex-col justify-center gap-4 p-10"
        style={{ background: "radial-gradient(900px 600px at 85% 0%, rgb(51 140 237 / 0.25), transparent 60%), radial-gradient(700px 500px at 0% 100%, rgb(244 114 182 / 0.12), transparent 60%), #070a12" }}>
        <div className="text-center">
          <h1 className="text-6xl font-black tracking-tight">
            Esteira <span className="bg-gradient-to-r from-[#38bdf8] to-[#818cf8] bg-clip-text italic text-transparent">QA</span>
          </h1>
          <p className="mt-2 text-2xl italic text-tinta2">Do PR à Produção, com prova em cada etapa</p>
        </div>
        <Jornada etapas={ETAPAS} fixo={fixo} titulo="Sua esteira" destaque="em 1 clique" subtitulo="qualquer stack · Linux e Windows · GitHub, GitLab e Azure" />
        <p className="text-center text-sm text-tinta3">VelosoSolution · Esteira QA</p>
      </div>
    </div>
  );
}
