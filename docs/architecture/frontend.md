# Arquitetura do frontend

SPA em **React + TypeScript construída com Vite** ([ADR-0006](../adr/0006-spa-com-vite.md)), organizada por funcionalidade. O código que fala com a API é gerado a partir da mesma OpenAPI que o backend usa ([ADR-0003](../adr/0003-openapi-primeiro.md)).

## Diagrama

```mermaid
flowchart TB
    subgraph ROUTES["Rotas (React Router)"]
        direction LR
        PUB["Pública: / · /produtos/:id<br/><small>sem sessão · cache 60 s</small>"]
        BO["Backoffice: /app/** (lazy loading)<br/><small>RequireAuth + RequireRole antes de renderizar</small>"]
    end

    subgraph FEAT["features/"]
        direction LR
        F1[catalogo] ~~~ F2[painel] ~~~ F3[stock] ~~~ F4[venda] ~~~ F5[produtos] ~~~ F6[relatorios] ~~~ F7[utilizadores] ~~~ F8[vendas] ~~~ F9[auditoria]
    end

    subgraph SHARED["shared/"]
        direction LR
        UI["UI partilhada<br/><small>design system Horta Fresca (tokens CSS, claro e escuro) · formatação de €, kg, L e datas pt-PT</small>"]
        FORMS["Formulários<br/><small>formulários nativos + useState · validação HTML · erros 400/422 da API</small>"]
    end

    TQ["TanStack Query<br/><small>cache, invalidação após mutações, novas tentativas · hooks gerados pelo orval</small>"]

    subgraph DATA["api/ · auth/"]
        direction LR
        CLIENT["Cliente fetch gerado (não editar)<br/><small>junta o Bearer · renova no 401 · repete uma vez</small>"]
        AUTHP["AuthProvider<br/><small>access token só em memória · papel</small>"]
    end

    API[("API Go · /api/v1<br/><small>mesma origem via rewrite da Vercel</small>")]

    PUB --> F1
    BO --> F2 & F3 & F4 & F5 & F6 & F7
    FEAT --> SHARED
    FEAT --> TQ --> CLIENT
    AUTHP -. "token" .-> CLIENT
    CLIENT -- "HTTPS" --> API

    classDef hot fill:#e1eee0,stroke:#2e6a3b,stroke-width:2px,color:#1b221e
    class BO,F4,AUTHP hot
```

Cada funcionalidade tem as suas páginas, componentes e hooks; só a pasta `shared/` é partilhada. Os tipos, os hooks do TanStack Query e os esquemas zod são gerados pelo **orval** a partir da OpenAPI, por isso uma alteração ao contrato que parta o frontend falha no build.

As guardas de rota só melhoram a experiência: **a autorização real é sempre do servidor**.

## Estrutura

```
web/src/
├── app/            router, providers, layouts (público e backoffice)
├── features/
│   ├── catalogo/   páginas, componentes e hooks da funcionalidade
│   ├── painel/
│   ├── stock/
│   ├── venda/
│   ├── produtos/
│   ├── relatorios/
│   ├── vendas/      histórico do dia e anulação de vendas
│   ├── auditoria/   registo de auditoria (gestor)
│   └── utilizadores/
├── shared/
│   ├── ui/         componentes base (Button, Chip, StockPill, SeasonTip, ícones)
│   ├── theme/      tema claro/escuro (ThemeToggle)
│   ├── styles/     tokens.css
│   ├── lib/        formatação (€, kg, L, datas), utilitários
│   └── hooks/
└── api/            gerado pelo orval (não editar à mão)
```

## Convenções

- **O estado do servidor fica no TanStack Query** e o estado de UI fica local (o carrinho da venda é estado do ecrã, em memória: sobrevive à renovação da sessão e nunca vai para o `localStorage`). Sem Redux.
- **Ecrã de venda pensado para tablet:** alvos de toque de pelo menos 44 px, teclado numérico (`inputMode` decimal ou numérico, conforme a unidade) e pesquisa sem acentos sobre a lista de produtos já carregada. O total à vista é só uma pré-visualização: o servidor volta a calcular tudo. A `Idempotency-Key` (`crypto.randomUUID()`) é a mesma enquanto o carrinho não muda, para uma repetição depois de uma falha de rede nunca gravar a venda duas vezes.
- **Estado de arranque a frio:** se a API demorar mais de 3 s, aparece “a acordar o servidor”.
- **`dangerouslySetInnerHTML` proibido** por regra de ESLint.
- **Testes:** Vitest + Testing Library nos componentes, MSW para simular a API, Playwright + axe-core nos fluxos E2E.

## Stack

| Área | Escolha |
|---|---|
| Build | Vite |
| UI | React + TypeScript (strict) |
| Rotas | React Router |
| Estado do servidor | TanStack Query |
| Formulários | Formulários nativos com `useState` e validação HTML (`required`, `maxLength`); a API é quem decide (400/422 mostrados no formulário). Os esquemas zod gerados pelo orval existem, mas os ecrãs não os usam |
| Componentes | Próprios, com variáveis CSS ([ADR-0013](../adr/0013-design-system-horta-fresca.md), [design system](../design/design-system.md)) |
| Cliente da API | orval (gerado da OpenAPI) |
| Testes | Vitest, Testing Library, MSW, Playwright, axe-core |
