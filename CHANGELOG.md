# Changelog

As alterações de cada versão publicada em produção. O formato segue o [Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/) e as versões seguem o [Semantic Versioning](https://semver.org/lang/pt-BR/). Cada release é um merge da `dev` na `main` com uma etiqueta `vX.Y.Z` ([devops.md](docs/architecture/devops.md), secção 7).

## [Por publicar]

## [1.0.0] - 2026-12-07

Primeira versão em produção (#19).

### Funcionalidades

- **Autenticação e utilizadores** (#8, #9): login com e-mail e palavra-passe, sessão com access token de 15 minutos e refresh token rotativo de 7 dias em cookie `HttpOnly`; papéis gestor e funcionário; gestão de contas pelo gestor. As palavras-passe que aparecem em listas de fugas públicas são recusadas (#19).
- **Produtos e categorias** (#10, #21): preço em cêntimos, IVA, época do ano, imagem reprocessada (sem EXIF), edição com concorrência otimista (`ETag`/`If-Match`).
- **Catálogo público** (#11): produtos da época com disponibilidade, sem sessão.
- **Stock por lotes** (#12, #13, #14): entradas com validade, saída FEFO, ajustes e quebras com motivo, consulta de stock e alerta diário de stock baixo e validades próximas.
- **Vendas ao balcão** (#15, #16): venda em tablet com idempotência e stock tirado na mesma transação; anulação que devolve o stock.
- **Relatórios** (#17): vendas por dia, semana e mês, com exportação CSV.
- **Auditoria** (#18): cada alteração e cada início de sessão registados na mesma transação; IPs apagados ao fim de 90 dias.

### Operação

- Staging publicado a cada merge na `dev`, com 141 testes E2E em três tamanhos de ecrã (#7).
- Produção na Vercel, Render e Neon, publicada pelo `deploy.yml` só com uma árvore que passou no staging; testes de fumo só de leitura no fim (#19).
- Backup semanal da base de dados, cifrado com age e guardado 30 dias, com o restauro verificado em cada execução (#19).
- Jobs agendados (alertas de stock e limpeza de IPs) em staging e em produção (#19).
- Teste de carga k6 contra o staging (RNF-03, #19).
- O projeto passa a chamar-se Farm Market (repositório `farmMarket`, serviços `farmmarket`) antes da primeira release (#72).

### Segurança

- Checklist OWASP ASVS 4.0 nível 1 revista linha a linha ([asvs-checklist.md](docs/security/asvs-checklist.md)).
- A recusa da validação OpenAPI deixa de escrever no log o valor recusado, que podia ser uma palavra-passe (#19).
- Fronteiras entre módulos verificadas no CI pelo `depguard` (#19).
- Os previews da Vercel falam sempre com a API de staging, nunca com a de produção (#19).

[Por publicar]: https://github.com/VascoDuart/farmMarket/compare/v1.0.0...dev
[1.0.0]: https://github.com/VascoDuart/farmMarket/releases/tag/v1.0.0
