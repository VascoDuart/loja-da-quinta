# 0017. Auditoria gravada na transação de cada alteração, com os IPs limpos por uma função estreita

- **Estado:** Aceite
- **Data:** 2026-12-03

## Contexto

Todas as alterações de dados e os inícios de sessão ficam na auditoria, com o autor, o IP, a hora e a entidade (RF-16). O gestor pesquisa-a (RF-17). A auditoria só serve se for completa: não pode haver uma alteração sem registo nem um registo de uma alteração que não aconteceu. Também não pode ser apagada nem editada pela API (ameaça de repúdio no [modelo de ameaças](../security/threat-model.md)). O papel `app` só tem `INSERT` e `SELECT` em `audit_log`.

Há uma exceção: o RGPD obriga a apagar os IPs ao fim de 90 dias (RNF-13). Quem faz isso é um job, e o job corre na API, com o papel `app`, que não tem `UPDATE`.

Os módulos não leem as tabelas uns dos outros ([ADR-0001](0001-monolito-modular.md)), e a tabela `audit_log` é do módulo `audit`.

## Opções consideradas

1. **Gravar depois da alteração, numa transação própria** (ou num evento em memória). É simples, mas se a API morrer entre as duas transações fica uma alteração sem registo.
2. **Triggers na base de dados em cada tabela.** O registo fica completo, mas o trigger não sabe quem fez a alteração nem de que IP, a não ser que a API o passe por variáveis de sessão. As regras ficariam espalhadas em PL/pgSQL.
3. **Uma porta de auditoria chamada pelo store de cada módulo, dentro da transação da alteração.** O registo e a alteração são confirmados ou desfeitos juntos.

Para os IPs:

1. Dar `UPDATE` ao `app`: deixava a API reescrever qualquer evento.
2. Um papel próprio para o job, com outra ligação à base de dados: mais um segredo e uma variável na Render.
3. **Uma função `SECURITY DEFINER`, criada pelo `migrator`, só com `EXECUTE` para o `app`**, mais um trigger que só aceita essa alteração.

## Decisão

A opção 3 nos dois casos.

- **Gravar:** o pacote `internal/platform/auditlog` define o `Event` (ação, entidade, id, metadados) e a porta `Recorder.Record(ctx, tx, evento)`. O módulo `audit` implementa-a e é o único que lê a tabela. Cada store (auth, users, catalog, inventory, sales) chama-a no seu `tx`, depois da alteração. O autor vem da sessão e o IP vem do pedido (o mesmo `ClientIP` do rate limit), os dois pelo contexto. Num login, que ainda não tem sessão, o autor é passado no evento.
- **O que se grava:** numa edição, só os campos que mudaram, cada um com o valor de antes e o de depois (`changes`). As palavras-passe, os hashes e os tokens nunca entram: a troca de palavra-passe fica só como `passwordChanged: true`. Num login falhado grava-se o IP e o id da conta, se o e-mail existir, mas nunca o e-mail escrito, que pode ser uma palavra-passe escrita no campo errado. Uma tentativa bloqueada pelos limites de login não se grava (fica só no log), para uma enxurrada de tentativas não encher a tabela. Tentativas recusadas (403, 409, 422) e renovações de sessão também não se gravam; a reutilização de um refresh token grava-se.
- **Só de acrescento:** um trigger recusa `DELETE`, `TRUNCATE` e qualquer `UPDATE` a toda a gente, incluindo o dono das tabelas (erro 42501), com uma exceção: passar o `ip` de uma linha com mais de 90 dias a `NULL`, sem mexer em mais nada.
- **Os 90 dias:** a função `audit_clear_old_ips()` não tem argumentos (o `app` não pode encurtar o prazo), corre como o dono e só anula os IPs antigos. Tem o `search_path` fixo no schema das tabelas, com o `pg_temp` no fim. O `EXECUTE` é tirado ao `PUBLIC` e dado só ao `app`. O job segue o [ADR-0015](0015-alertas-diarios-por-agendamento-externo.md): `POST /api/v1/jobs/audit-ip-cleanup` com o `jobToken`, chamado uma vez por dia pelo workflow `audit-ip-cleanup.yml` (`scripts/audit-ip-cleanup.sh`). Repetir não muda nada. Quando limpa alguma linha, regista `audit_log.ips_cleared` com o número de linhas.

## Consequências

- Uma falha ao gravar o evento desfaz a alteração: a auditoria nunca fica para trás. O custo é um `INSERT` a mais em cada transação.
- O catálogo e os utilizadores passaram a escrever em transações, com a linha bloqueada (`FOR UPDATE`) antes de uma edição ou de um apagamento, para o "antes" do evento ser o que foi de facto alterado.
- Um módulo novo que escreva dados tem de receber o `Recorder` e gravar o seu evento. O ecrã e o contrato têm uma lista fechada de ações (`AuditAction`): uma ação nova muda a OpenAPI.
- A pesquisa devolve o autor só pelo id; o ecrã tira os nomes de `GET /users`, que o gestor já pode ler. Assim o módulo `audit` não lê a tabela `users`.
- Não há variáveis de ambiente novas: o job usa o `JOBS_TOKEN` que já existe. Como no ADR-0015, o agendamento só corre com o workflow na `main` (a partir da release, #19). Até lá, corre-se o script à mão.
- O `migrator` continua a poder fazer DDL: quem tem o papel do dono pode sempre desligar o trigger. A proteção é contra a API e contra erros, não contra quem administra a base de dados.
