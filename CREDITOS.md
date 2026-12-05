# Créditos e origem

A Esteira QA foi escrita do zero, em Go, para a esteira da VelosoSolution / comunidade DevHumilde.

**Inspiração conceitual:** [qa-orchestrator](https://github.com/andreline/qa-orchestrator), de Andreline Lira
(licença MIT), um plugin para Claude Code que aplica IA à engenharia de qualidade com governança. Daquele
projeto vieram ideias, que são de domínio comum na área de QA: não aceitar resultado sem evidência, separar
severidade de prioridade e tratar instruções em documentos como dados.

**Nada foi copiado:** nenhum código, texto, demonstração, imagem ou marca (QARENA inclusive). A arquitetura é
outra: registro de eventos encadeado por hash em vez de estado mutável, portão de CI com política configurável,
importadores de TRX/JUnit/go test/Playwright, painel central com recebimento auditado, binário único sem runtime.
