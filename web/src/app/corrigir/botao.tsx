"use client";

import { useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { conectarVercel, corrigir } from "./acoes";

export function BotaoCorrigir({ repo, id, rotulo }: { repo: string; id: string; rotulo: string }) {
  const [pendente, iniciar] = useTransition();
  const router = useRouter();
  const [res, setRes] = useState<{ ok: boolean; texto: string; link?: string } | null>(null);
  return (
    <div className="flex flex-wrap items-center gap-3">
      <button
        className="botao-pri"
        disabled={pendente || res?.ok}
        onClick={() =>
          iniciar(async () => {
            const r = await corrigir(repo, id);
            setRes(r.ok ? { ok: true, texto: r.dados.mensagem, link: r.dados.pr?.html_url } : { ok: false, texto: r.erro });
            // refaz o diagnóstico na tela depois de corrigir (o resultado fica visível alguns segundos)
            if (r.ok) setTimeout(() => router.refresh(), 4000);
          })
        }
      >
        {pendente ? "Corrigindo…" : res?.ok ? "✓ Feito" : rotulo}
      </button>
      {res && (
        <span className={res.ok ? "text-[#3fcf8e]" : "text-[#f08a5d]"}>
          {res.ok ? "✓ " : "✕ "}
          {res.texto}{" "}
          {res.link && (
            <a className="underline" href={res.link} target="_blank" rel="noreferrer">
              ver PR ↗
            </a>
          )}
        </span>
      )}
    </div>
  );
}

export function BotaoCorrigirTodos({ repo, problemas }: { repo: string; problemas: { id: string; titulo: string }[] }) {
  const [pendente, iniciar] = useTransition();
  const [resultados, setResultados] = useState<{ id: string; titulo: string; ok: boolean; texto: string; link?: string }[]>([]);
  const [andamento, setAndamento] = useState(0);
  const habilitado = Boolean(repo) && problemas.length > 0;
  const router = useRouter();

  return (
    <div className="flex flex-wrap items-center gap-3">
      <button
        className="botao-pri"
        type="button"
        disabled={!habilitado || pendente || resultados.length > 0}
        title={!habilitado ? "Diagnostique um repositório com correções automáticas" : undefined}
        onClick={() =>
          iniciar(async () => {
            setResultados([]);
            for (const [i, problema] of problemas.entries()) {
              setAndamento(i + 1);
              const r = await corrigir(repo, problema.id);
              setResultados((anteriores) => [
                ...anteriores,
                r.ok
                  ? { id: problema.id, titulo: problema.titulo, ok: true, texto: r.dados.mensagem, link: r.dados.pr?.html_url }
                  : { id: problema.id, titulo: problema.titulo, ok: false, texto: r.erro },
              ]);
            }
            setTimeout(() => router.refresh(), 4000);
          })
        }
      >
        {pendente ? `Corrigindo ${andamento}/${problemas.length}…` : resultados.length ? `Concluído ${resultados.filter((r) => r.ok).length}/${problemas.length}` : "Corrigir"}
      </button>
      {resultados.length > 0 && (
        <ul className="w-full space-y-1 text-sm">
          {resultados.map((r) => (
            <li key={r.id} className={r.ok ? "text-[#3fcf8e]" : "text-[#f08a5d]"}>
              {r.ok ? "✓" : "✕"} {r.titulo}: {r.texto}{" "}
              {r.link && (
                <a className="underline" href={r.link} target="_blank" rel="noreferrer">
                  ver PR ↗
                </a>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function ConectarVercel() {
  const [token, setToken] = useState("");
  const [pendente, iniciar] = useTransition();
  const [res, setRes] = useState<{ ok: boolean; texto: string } | null>(null);
  const router = useRouter();
  return (
    <div className="rounded-xl border border-s1/40 bg-s1/5 p-4">
      <p className="font-semibold">Conectar a Vercel para corrigir daqui</p>
      <p className="mt-1 text-tinta2">
        Crie um token em{" "}
        <a className="underline" href="https://vercel.com/account/tokens" target="_blank" rel="noreferrer">
          vercel.com/account/tokens ↗
        </a>{" "}
        (escopo: a conta ou o time do projeto) e cole aqui. Ele fica só no servidor do painel.
      </p>
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <input
          type="password"
          autoComplete="off"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          placeholder="token da Vercel"
          className="min-w-72 flex-1 rounded-xl border border-linha bg-[#0b0d13] px-3 py-2 font-mono"
        />
        <button
          className="botao-pri"
          disabled={pendente || token.trim().length < 16}
          onClick={() =>
            iniciar(async () => {
              const r = await conectarVercel(token);
              if (r.ok) {
                setToken("");
                setRes({ ok: true, texto: "Conectado como " + r.conta + ". O botão de publicar já aparece." });
                router.refresh();
              } else setRes({ ok: false, texto: r.erro });
            })
          }
        >
          {pendente ? "Conferindo…" : "Conectar Vercel"}
        </button>
      </div>
      {res && <p className={`mt-2 ${res.ok ? "text-[#3fcf8e]" : "text-[#f08a5d]"}`}>{(res.ok ? "✓ " : "✕ ") + res.texto}</p>}
    </div>
  );
}
