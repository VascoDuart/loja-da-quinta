# Matriz de autorização

Tudo é negado por omissão. Cada linha transforma-se num teste de integração (`TestAuthorizationMatrix`): cada papel chama o endpoint e confirma a resposta esperada (2xx ou 401/403).

**Onde está a regra:** na própria OpenAPI. Cada operação declara os papéis com acesso na lista do `bearerAuth`:

```yaml
security:
  - bearerAuth: [funcionario, gestor]
```

O valor por omissão da spec é `bearerAuth: []`, que não deixa ninguém entrar: um endpoint novo esquecido dá 403 a todos, em vez de ficar aberto. As operações públicas declaram `security: []` e têm de estar na lista `publicOperations` de um teste (`TestEveryOperationDeclaresItsAccess`), por isso abrir um endpoint fica sempre visível no PR.

| Endpoint | Visitante | Funcionário | Gestor |
|---|:---:|:---:|:---:|
| `GET /public/catalog` | ✓ | ✓ | ✓ |
| `GET /public/products/{id}/image` | ✓ | ✓ | ✓ |
| `POST /auth/login` · `/auth/refresh` · `/auth/logout` | ✓ | ✓ | ✓ |
| `GET /me` | 401 | ✓ | ✓ |
| `GET /stock` · `GET /products` · `GET /products/{id}` · `GET /categories` | 401 | ✓ | ✓ |
| `POST /stock/lots` · `GET /stock/lots` | 401 | ✓ | ✓ |
| `POST /sales` | 401 | ✓ | ✓ |
| `POST /stock/adjustments` | 401 | 403 | ✓ |
| `GET /sales` · `POST /sales/{id}/void` | 401 | 403 | ✓ |
| `POST` · `PUT` · `DELETE /products` · `POST` · `PATCH` · `DELETE /categories` | 401 | 403 | ✓ |
| `PUT` · `DELETE /products/{id}/image` | 401 | 403 | ✓ |
| `GET /reports/*` | 401 | 403 | ✓ |
| `GET` · `POST /users` · `PATCH /users/{id}` | 401 | 403 | ✓ |
| `GET /audit` | 401 | 403 | ✓ |
| `POST /jobs/stock-alerts` · `POST /jobs/audit-ip-cleanup` | 401 | 401 | 401 |

**401** quando não há sessão; **403** quando há sessão mas o papel não chega.

## Jobs agendados

`POST /jobs/stock-alerts` e `POST /jobs/audit-ip-cleanup` (os IPs da auditoria com mais de 90 dias, [ADR-0017](../adr/0017-auditoria-na-transacao-de-cada-alteracao.md)) não são de nenhum utilizador: só aceita o token dos jobs no cabeçalho `X-Job-Token` (esquema `jobToken` da spec, [ADR-0015](../adr/0015-alertas-diarios-por-agendamento-externo.md)). Uma sessão, mesmo de gestor, recebe `401`; e o token não abre mais nenhum endpoint além dos jobs. A comparação é em tempo constante e, sem `JOBS_TOKEN` configurado, ninguém entra. Como nas públicas, a operação tem de estar numa lista do teste (`jobOperations`) e declarar só esse esquema, sem papéis.

## Notas por endpoint

Regras de `/users` além do papel: não há `DELETE` (um utilizador fica no histórico e só se desativa), e o gestor não pode desativar nem despromover a própria conta (`409`), para haver sempre um gestor ativo. O serviço `users` volta a verificar o papel, mesmo depois do RBAC da API.

`POST /stock/lots` (entrada de stock) é para o funcionário e o gestor. O serviço `inventory` volta a verificar o papel, e o autor do movimento vem sempre da sessão, nunca do pedido (um campo a mais no corpo dá `400`).

`POST /stock/adjustments` (ajustes e quebras) é só para o gestor. O serviço `inventory` volta a verificar o papel, o autor vem da sessão e o motivo é obrigatório. `GET /stock/lots` (os lotes de um produto, para o ecrã de ajustes) é uma leitura para o funcionário e o gestor, como `GET /stock`. Mudar a unidade de um produto que já tem lotes dá `409` a toda a gente, gestor incluído.

`GET /stock` (a consulta por produto e por lote) é para o funcionário e o gestor, e o serviço `inventory` volta a verificar o papel. Mostra quantidades e o limiar de stock baixo, que nunca saem no catálogo público.

`GET /reports/sales` (relatórios de vendas) é só para o gestor, e o serviço `sales` volta a verificar o papel. Só lê.

`GET /audit` (a auditoria) é só para o gestor, e o serviço `audit` volta a verificar o papel. Só lê; ninguém edita nem apaga eventos pela API.

`GET /public/catalog` é público e igual para toda a gente: só devolve produtos ativos e visíveis no catálogo (`isPublic`), com os campos do DTO `CatalogItem` (nome, categoria, unidade, preço por unidade, época, imagem e disponibilidade). Nunca devolve quantidades, IVA, limiar de stock, estado "ativo" nem datas, mesmo a um gestor autenticado: o backoffice usa `GET /products`. A disponibilidade vem do stock real (só os lotes dentro da validade): sem stock, o produto aparece esgotado. A resposta tem `Cache-Control: public, max-age=60`.

Todos os caminhos têm o prefixo `/api/v1`.

## IDOR: acesso a objetos pelo ID

Revisto no #19 (ASVS V4, 4.2.1). Um IDOR é alguém chegar a um objeto que não é seu mudando o ID no pedido. Nesta app:

- **Não há objetos de um utilizador.** É uma só loja (um único *tenant*): produtos, lotes, vendas, relatórios e auditoria são da loja, não de quem os criou. O acesso a cada objeto decide-se pelo **papel**, na tabela acima, e cada serviço volta a verificar o papel (`requireGestor`, `requireStaff`). Mudar o ID nunca dá acesso a uma operação que o papel não tem.
- **O autor vem sempre da sessão.** Quem regista uma venda, uma entrada de stock, um ajuste ou uma alteração auditada é o `identity.Principal` do token, nunca um campo do pedido (um campo a mais no corpo dá `400`).
- **A própria conta e a própria sessão:** o refresh token vive num cookie `HttpOnly` e só renova ou termina a sessão de quem o tem. `/users/{id}` é só para o gestor, e o gestor não pode desativar nem despromover a própria conta.
- **IDs não sequenciais:** produtos, categorias, lotes, vendas e utilizadores usam UUID v4 (`gen_random_uuid()`), que não se adivinham. São números sequenciais só o número da venda (mostrado no talão, nunca usado para procurar) e o ID da auditoria (lido só pelo gestor).
- **Imagens públicas:** `GET /public/products/{id}/image` exige também a versão, que é o SHA-256 da imagem. Sem o URL que o catálogo publica, ninguém chega à imagem, nem de um produto que não esteja à venda.

Os testes de autorização gerados a partir da OpenAPI (`authz_spec_test.go`) provam o `401` e o `403` de cada operação. Os testes de cada serviço provam que o autor vem da sessão.
