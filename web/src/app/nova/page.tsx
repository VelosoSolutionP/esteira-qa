import { gh } from "@/lib/github";
import { Fabrica } from "./fabrica";

export const dynamic = "force-dynamic";

export default async function Nova({ searchParams }: { searchParams: Promise<{ repo?: string }> }) {
  const { repo } = await searchParams;
  try {
    const repos = await gh.repos();
    return (
      <div className="space-y-6">
        <header>
          <div className="text-xs text-tinta2">Fábrica de esteira</div>
          <h1 className="mt-1 text-3xl font-semibold tracking-tight">
            Nova <span className="brilho">esteira</span>
          </h1>
          <p className="mt-2 max-w-2xl text-tinta2">
            Escolha o repositório. A fábrica gera a base com o ZEST Pipeline, acrescenta a promoção de ambiente (
            <span className="font-mono">pe</span>) e o portão de QA (<span className="font-mono">eqa</span>) e abre um PR. Nada muda no
            repositório até você fazer o merge.
          </p>
        </header>
        <Fabrica repos={repos} inicial={repo} />
      </div>
    );
  } catch (e) {
    return (
      <div className="cartao mx-auto mt-16 max-w-xl p-8">
        <h1 className="text-lg font-semibold">Fábrica desligada</h1>
        <p className="mt-2 text-tinta2">O <code>eqa servir</code> precisa de acesso ao GitHub (login do <code>gh</code>).</p>
        <pre className="mt-4 overflow-x-auto rounded-xl bg-placa2 p-3 text-xs text-tinta3">{(e as Error).message}</pre>
      </div>
    );
  }
}
