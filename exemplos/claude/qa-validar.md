---
description: Valida uma história/issue com a Esteira QA (requisitos → riscos → cenários → execução com evidência → triagem → portão)
---

Valide $ARGUMENTS usando o `eqa`. Regras que o próprio eqa garante (não tente contornar):
nenhum `passou`/`falhou` sem evidência; `bloqueado`/`pulado` com motivo; defeito só com execução
`falhou` + esperado × obtido + severidade e prioridade justificadas separadamente; registro em `.qa/` só pelo eqa.

1. `eqa rodada status` — se já houver rodada para isso, **retome** pelos "Próximos passos"; senão `eqa rodada nova --titulo ...`.
2. Extraia requisitos atômicos e testáveis; ambiguidade vira `eqa achado --tipo duvida`, não suposição.
3. Riscos (impacto × probabilidade 1–3). Requisitos de "não deve acontecer" marcados com `"ausencia": true`.
4. Cenários: positivo, negativo, borda, por perfil/estado, segurança quando couber. Grave tudo num `plano.json` e rode `eqa plano`.
5. Execute: testes automatizados → `eqa importar`; API → spec em `qa/api/*.json` + `eqa api`; manual → `eqa executar --evidencia`.
   Só ambientes `Permitido=sim` do `qa.ini`. Serviço fora do ar é `bloqueado`, nunca `falhou`.
6. Triagem de cada falha: defeito, risco, dúvida, melhoria ou ambiente (`eqa achado`).
7. `eqa portao --relatorio qa-relatorio`. Mostre a decisão e os motivos. Números só do relatório, nunca digitados à mão.
