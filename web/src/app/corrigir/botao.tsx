"use client";

import { useState, useTransition } from "react";
import { corrigir } from "./acoes";

export function BotaoCorrigir({ repo, id, rotulo }: { repo: string; id: string; rotulo: string }) {
  const [pendente, iniciar] = useTransition();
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
