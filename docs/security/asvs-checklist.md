# Checklist OWASP ASVS 4.0 · nível 1

Subconjunto aplicável ao MVP. Atualizar o estado em cada release para a `main` (RNF-01). Última revisão: release v1.0.0 (#19, dezembro de 2026), cada linha verificada no código.

Estado: ⬜ por fazer · 🟡 em curso · ✅ feito · ➖ não aplicável

| Capítulo | Requisito (resumo) | Onde | Estado |
|---|---|---|---|
| V2 Autenticação | Palavras-passe com pelo menos 12 caracteres, sem regras de composição | `users` | ✅ |
| V2 Autenticação | Palavras-passe verificadas contra listas de palavras-passe comprometidas | `users` + `platform/password` (lista local de ~30 000 palavras-passe divulgadas com 12 ou mais caracteres, sem chamadas externas) | ✅ |
| V2 Autenticação | Proteção contra força bruta (rate limit, bloqueio progressivo) | middleware + `auth` | ✅ |
| V2 Autenticação | Hash com algoritmo adaptativo (argon2id) | `platform/password` | ✅ |
| V3 Sessões | Tokens de sessão gerados com CSPRNG e com pelo menos 128 bits | `auth` (256 bits) | ✅ |
| V3 Sessões | Logout invalida a sessão no servidor | `auth` | ✅ |
| V3 Sessões | Cookies com `Secure`, `HttpOnly` e `SameSite` | `auth` | ✅ |
| V3 Sessões | Desativar um utilizador termina as suas sessões | `users` + `auth` | ✅ (também ao mudar o papel ou a palavra-passe) |
| V4 Controlo de acesso | Negado por omissão; verificação no servidor em cada pedido | OpenAPI (`security`) + `auth.Authorizer` | ✅ |
| V4 Controlo de acesso | Chamadas entre máquinas autenticadas com credencial própria e privilégio mínimo | `jobToken` (só os jobs agendados; token ≥ 32 caracteres, tempo constante, obrigatório fora do ambiente local) | ✅ |
| V4 Controlo de acesso | Proteção contra IDOR (verificação de posse/papel no serviço) | serviços ([análise na matriz](authz-matrix.md#idor-acesso-a-objetos-pelo-id)) | ✅ |
| V4 Controlo de acesso | Proteção CSRF nos endpoints com cookie | `auth` (`SameSite=Strict` + `X-CSRF`) | ✅ |
| V5 Validação | Validação de entrada contra esquema (OpenAPI) | `httpserver` (kin-openapi valida parâmetros e corpo de cada pedido antes do handler; 400 genérico) | ✅ |
| V5 Validação | Queries parametrizadas em todo o acesso à BD | `postgres.go` (sqlc; nenhum SQL montado com texto fora do código gerado) | ✅ |
| V5 Validação | Saída codificada no contexto (React + CSP) | `web/` (sem `dangerouslySetInnerHTML`; CSP sem `unsafe-inline`, testada no E2E) | ✅ |
| V7 Erros e logs | Erros sem detalhes internos para o cliente | `httpx.WriteProblem` (problem+json com mensagens fixas; 500 = "Ocorreu um erro inesperado.") | ✅ |
| V7 Erros e logs | Logs sem credenciais, tokens nem dados pessoais desnecessários | `middleware/accesslog` (método, caminho sem query, estado) + `httpserver` (a recusa da validação OpenAPI regista o campo e a regra, nunca o valor: corrigido no #19, testado) | ✅ |
| V7 Erros e logs | Eventos de segurança (inícios de sessão, falhados também, e alterações de dados) registados com autor, IP e hora, protegidos contra alteração e sem credenciais | `audit` (ADR-0017) | ✅ |
| V8 Dados | Dados sensíveis fora de URLs e de `localStorage` | `web/` (testado no E2E) | ✅ |
| V9 Comunicações | TLS em todas as ligações (browser, proxy, BD, e-mail) | Vercel (HTTPS + HSTS), rewrite para `https://` da Render, `DATABASE_URL` com `sslmode=require` obrigatório em staging e produção (`config`), Resend por HTTPS | ✅ |
| V10 Código malicioso | Dependências analisadas no CI | `security.yml` (govulncheck, Trivy, CodeQL) | ✅ |
| V11 Lógica de negócio | Regras de negócio verificadas no servidor, com limites realistas (quantidade e datas de um lote, stock nunca negativo, também com pedidos em simultâneo; unidade de um produto com lotes fixa) | `inventory` (lote bloqueado com `FOR UPDATE`) + `CHECK` e chave estrangeira `(product_id, unit)` na BD, com testes de concorrência | ✅ |
| V12 Ficheiros | Tamanho máximo do upload (5 MB) e de píxeis (40 MP) | `catalog` (píxeis lidos antes de descodificar) | ✅ |
| V12 Ficheiros | Tipo verificado pelo conteúdo, nunca pela extensão nem pelo `Content-Type` | `catalog` | ✅ |
| V12 Ficheiros | Ficheiro reprocessado; o original não é guardado nem servido | `catalog` (EXIF e GPS removidos, testado) | ✅ |
| V12 Ficheiros | Ficheiros servidos com `Content-Type` fixo e `nosniff` | `catalog` + middleware | ✅ |
| V13 API | Limites de tamanho e de taxa nos pedidos | middleware (1 MiB; 5 MB só no upload de imagens) | ✅ |
| V14 Configuração | Cabeçalhos de segurança (CSP, HSTS, nosniff, frame-ancestors) | `vercel.json` + middleware (testado contra staging e produção em `e2e/staging.spec.ts`) | ✅ |
| V14 Configuração | Segredos fora do código e do repositório | gitleaks em cada PR (todo o histórico do PR), `.gitignore`, segredos só no GitHub (Environment `production` limitado à `main`) e na Render | ✅ |
