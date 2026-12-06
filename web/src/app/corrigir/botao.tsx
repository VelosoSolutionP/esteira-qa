"use client";

import { useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { conectarVercel, corrigir, corrigirTudo } from "./acoes";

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
  const [resultados, setResultados] = useState<{ id: string; titulo: string; ok: boolean; texto: string; link?: string }[] | null>(null);
  const router = useRouter();
  const habilitado = Boolean(repo) && problemas.length > 0;

  return (
    <div className="flex flex-wrap items-center gap-3">
      <button
        className="botao-pri"
        type="button"
        disabled={!habilitado || pendente}
        title={!habilitado ? "Nada com correção automática neste repositório" : undefined}
        onClick={() =>
          iniciar(async () => {
            setResultados(null);
            const r = await corrigirTudo(repo);
            if (!r.ok) {
              setResultados([{ id: "erro", titulo: "Corrigir", ok: false, texto: r.erro }]);
              return;
            }
            setResultados(
              r.itens.length
                ? r.itens.map((i) => ({ id: i.id, titulo: i.titulo, ok: i.ok, texto: i.mensagem, link: i.pr?.html_url }))
                : [{ id: "nada", titulo: "Corrigir", ok: true, texto: "nada com correção automática no último resultado" }],
            );
            setTimeout(() => router.refresh(), 5000);
          })
        }
      >
        {pendente ? `Corrigindo ${problemas.length} problema(s)…` : `Corrigir tudo (${problemas.length})`}
      </button>
      {resultados && (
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
