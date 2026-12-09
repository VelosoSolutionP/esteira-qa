import type { Metadata } from "next";
import Link from "next/link";
import "./globals.css";

export const metadata: Metadata = { title: "Esteira QA", description: "Qualidade da esteira, com evidência" };

const nav = [
  { href: "/", rotulo: "Visão geral", icone: "◆" },
  { href: "/relatorio", rotulo: "Relatório da infra", icone: "▤" },
  { href: "/apresentacao", rotulo: "Apresentação", icone: "▶" },
  { href: "/nova", rotulo: "Nova esteira", icone: "＋" },
  { href: "/corrigir", rotulo: "Corrigir", icone: "✚" },
  { href: "/rodadas", rotulo: "Rodadas enviadas", icone: "≡" },
];

export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="pt-BR" className="dark">
      <body className="min-h-screen text-sm">
        <div className="flex min-h-screen">
          <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-linha bg-[#0b0d13]/80 px-4 py-6 backdrop-blur md:flex">
            <Link href="/" className="mb-8 flex items-center gap-2.5 px-2">
              <span className="grid h-8 w-8 place-items-center rounded-lg bg-gradient-to-br from-s1 to-s3 text-sm font-black text-white shadow-[0_0_24px_-4px_rgb(51_140_237/0.7)]">Q</span>
              <span>
                <span className="block text-sm font-semibold leading-tight">Esteira QA</span>
                <span className="block text-[11px] text-tinta3">portão com evidência</span>
              </span>
            </Link>
            <nav className="flex flex-col gap-1">
              {nav.map((n) => (
                <Link key={n.href} href={n.href}
                  className="flex items-center gap-3 rounded-xl px-3 py-2 text-tinta2 transition hover:bg-placa2 hover:text-tinta">
                  <span className="w-4 text-center text-xs">{n.icone}</span>
                  {n.rotulo}
                </Link>
              ))}
            </nav>
            <div className="mt-auto px-2 text-[11px] leading-relaxed text-tinta3">
              base ZEST Pipeline · promoção <span className="font-mono">pe</span> · portão <span className="font-mono">eqa</span>
            </div>
          </aside>
          <main className="min-w-0 flex-1 px-6 py-8 lg:px-10">
            <div className="mx-auto max-w-[1400px]">{children}</div>
          </main>
        </div>
      </body>
    </html>
  );
}
