# Casos de uso

## Âmbito do MVP

O MVP cobre a gestão interna da loja e um **catálogo público**. Contas de cliente e encomendas ficam para a v2.

| Dentro do MVP | Fora do MVP |
|---|---|
| Backoffice com papéis **Gestor** e **Funcionário** | Contas de cliente e encomendas para levantamento (v2) |
| Produtos e categorias: preço por kg, litro, unidade, molho ou dúzia, IVA, época e imagem ([ADR-0014](../adr/0014-imagens-dos-produtos-no-postgresql.md)) | Várias imagens por produto, galeria |
| Stock por lotes (colheita e validade) com saída FEFO | Pagamentos online (v3) |
| Vendas ao balcão em tablet, com anulação pelo gestor | Faturação certificada pela AT (ver [ADR-0011](../adr/0011-venda-nao-e-documento-fiscal.md)) |
| Relatórios e alertas diários de stock baixo e validade | Várias lojas, app nativa, integração com balanças |
| Catálogo público sem login | |
| Registo de auditoria de todas as alterações | |

## Glossário

| Termo | Significado |
|---|---|
| **Lote** | Entrada de stock de um produto, com quantidade, data de colheita e validade. |
| **FEFO** | *First Expired, First Out*: cada venda consome primeiro os lotes que expiram mais cedo. |
| **Quebra** | Saída de stock sem venda (estragado, oferta, erro de contagem). Exige motivo. |
| **Época** | Meses do ano em que o produto costuma estar disponível. |
| **Stock baixo** | Quantidade disponível abaixo do limiar definido no produto. |

## Atores

| Ator | Descrição |
|---|---|
| **Visitante** | Qualquer pessoa, sem sessão. Só consulta o catálogo público. |
| **Funcionário** | Atende ao balcão: regista entradas de stock e vendas. |
| **Gestor** | Dono da quinta. Pode fazer tudo o que o Funcionário faz e também gere preços, utilizadores, anulações e relatórios. |
| **Cliente** *(v2)* | Pessoa com conta que faz encomendas. |

## Diagrama

```mermaid
flowchart LR
    V(["👤 Visitante"])
    F(["👤 Funcionário"])
    G(["👤 Gestor"])

    subgraph S["Loja da Quinta · MVP"]
        UC10(["UC-10 Consultar catálogo público"])
        UC01(["UC-01 Iniciar e terminar sessão"])
        UC04(["UC-04 Registar entrada de stock"])
        UC06(["UC-06 Registar venda ao balcão"])
        UC09(["UC-09 Consultar stock e alertas"])
        UC03(["UC-03 Gerir produtos e categorias"])
        UC05(["UC-05 Ajustar stock e quebras"])
        UC07(["UC-07 Anular venda"])
        UC08(["UC-08 Consultar relatórios"])
        UC02(["UC-02 Gerir utilizadores"])
        UC11(["UC-11 Consultar auditoria"])
    end

    V --- UC10
    F --- UC01 & UC04 & UC06 & UC09
    G --- UC03 & UC05 & UC07 & UC08 & UC02 & UC11
    G -. "herda os casos de" .-> F
```

## Lista de casos de uso

| ID | Caso de uso | Ator principal | Versão |
|---|---|---|---|
| UC-01 | Iniciar e terminar sessão | Funcionário, Gestor | MVP |
| UC-02 | Gerir utilizadores e papéis | Gestor | MVP |
| UC-03 | Gerir produtos e categorias | Gestor | MVP |
| UC-04 | Registar entrada de stock (lote) | Funcionário | MVP |
| UC-05 | Ajustar stock e registar quebras | Gestor | MVP |
| UC-06 | Registar venda ao balcão | Funcionário | MVP |
| UC-07 | Anular venda | Gestor | MVP |
| UC-08 | Consultar relatórios de vendas | Gestor | MVP |
| UC-09 | Consultar stock e receber alertas | Funcionário, Gestor | MVP |
| UC-10 | Consultar catálogo público | Visitante | MVP |
| UC-11 | Consultar registo de auditoria | Gestor | MVP |
| UC-12 | Criar conta de cliente | Cliente | v2 |
| UC-13 | Encomendar para levantamento | Cliente | v2 |
| UC-14 | Preparar e entregar encomendas | Funcionário | v2 |

## UC-06 · Registar venda ao balcão

**Ator:** Funcionário
**Pré-condições:** o funcionário tem sessão iniciada; existem produtos ativos com stock.
**Pós-condições:** a venda fica gravada com estado `concluida`, o stock é abatido nos lotes por FEFO e fica um evento na auditoria.

### Fluxo principal

1. O funcionário abre o ecrã de venda.
2. Pesquisa um produto pelo nome e indica a quantidade: peso em kg ou volume em litros (até 3 casas decimais), ou número de unidades.
3. O sistema mostra o preço da linha e atualiza o total.
4. Repete os passos 2 e 3 para cada produto.
5. Escolhe o método de pagamento: numerário ou MB Way.
6. Confirma a venda.
7. O servidor recalcula preços e IVA a partir do catálogo, verifica o stock, abate os lotes por FEFO e grava a venda, os movimentos e a auditoria numa única transação.
8. O sistema mostra o número da venda e o resumo.

### Fluxos alternativos

- **7a. Stock insuficiente:** nada é gravado; o sistema indica o produto e a quantidade disponível.
- **6a. Cancelar antes de confirmar:** o carrinho é descartado e nada é gravado.
- **7b. Sessão expirada:** o frontend renova o token sem perder o carrinho; se a renovação falhar, pede login e mantém o carrinho em memória.
- **7c. Duplo clique ou falha de rede:** o pedido leva uma `Idempotency-Key`, e o servidor nunca grava a mesma venda duas vezes.

### Regras de negócio

- O preço vem sempre do servidor; preços enviados pelo cliente são ignorados.
- Os valores são calculados em cêntimos inteiros, com arredondamento por linha.
- O registo de venda **não é um documento fiscal** ([ADR-0011](../adr/0011-venda-nao-e-documento-fiscal.md)).

## UC-07 · Anular venda

**Ator:** Gestor
**Pré-condições:** o gestor tem sessão iniciada; a venda existe e está `concluida`.
**Pós-condições:** a venda fica `anulada`, o stock de cada linha volta ao lote de onde saiu (um movimento `anulacao` por lote, com o motivo e quem anulou) e a venda continua no registo.

### Fluxo principal

1. O gestor abre o ecrã de vendas, que mostra as vendas de hoje; pode escolher outro dia.
2. Escolhe a venda e toca em "Anular venda".
3. Escreve o motivo e confirma.
4. Numa única transação, o servidor bloqueia a venda, devolve o stock aos mesmos lotes e marca a venda como anulada.
5. O sistema confirma a anulação e mostra a venda como anulada.

### Fluxos alternativos

- **3a. Sem motivo:** nada é enviado; o sistema pede o motivo.
- **4a. A venda já foi anulada** (por exemplo, por outro gestor ao mesmo tempo): o servidor responde `409`, não mexe no stock e o ecrã volta a ler a lista.

### Regras de negócio

- Só o gestor anula vendas; o funcionário não vê o ecrã de vendas.
- Uma venda só se anula uma vez, e não há forma de a "desanular".
- O stock volta aos mesmos lotes, mesmo que já tenham passado a validade ([ADR-0010](../adr/0010-stock-por-lotes-fefo.md)); um lote fora de validade não volta a ser vendável.
- Uma venda anulada não conta para os relatórios.

## UC-08 · Consultar relatórios de vendas

**Ator:** Gestor
**Pré-condições:** o gestor tem sessão iniciada.
**Pós-condições:** nenhuma; o relatório só lê.

### Fluxo principal

1. O gestor abre os relatórios, que mostram os últimos 30 dias, dia a dia.
2. Pode agrupar por semana (as últimas 12) ou por mês (os últimos 12) e escolher o primeiro e o último dia.
3. O sistema mostra o total vendido, o número de vendas e o IVA incluído, o gráfico por período (com os mesmos valores em tabela), os totais por método de pagamento e os 10 produtos que mais venderam.
4. Se quiser, exporta os períodos ou os produtos em CSV (RF-14).

### Fluxos alternativos

- **2a. Primeiro dia depois do último:** o ecrã avisa e não pede o relatório.
- **2b. Intervalo com mais de 2 anos:** o servidor recusa (`422`) e o ecrã mostra a mensagem.
- **3a. Sem vendas no intervalo:** os totais ficam a zero e o ecrã diz que não há vendas.

### Regras de negócio

- Contam só as vendas concluídas; as anuladas ficam de fora.
- Os dias, as semanas (de segunda a domingo) e os meses são os de Lisboa. Nas semanas e nos meses cortados pelo intervalo só contam os dias escolhidos.
- Os produtos ordenam-se pelo valor vendido, porque quantidades em quilos, unidades ou molhos não se comparam.

## UC-11 · Consultar registo de auditoria

**Ator:** Gestor
**Pré-condições:** o gestor tem sessão iniciada.
**Pós-condições:** nenhuma; a consulta só lê.

### Fluxo principal

1. O gestor abre a auditoria, que mostra os eventos dos últimos 7 dias, do mais recente para o mais antigo.
2. Pode filtrar por utilizador, por entidade (sessões, utilizadores, categorias, produtos, imagens, lotes de stock, vendas) e pelo primeiro e o último dia.
3. Cada evento mostra o que aconteceu, quem o fez, quando, o registo a que se refere, o IP e os detalhes (numa edição, os campos que mudaram, antes e depois).
4. Com mais de 50 eventos, "Carregar mais" mostra os seguintes.

### Fluxos alternativos

- **2a. Primeiro dia depois do último:** o ecrã avisa e não faz a pesquisa.
- **2b. Período com mais de 366 dias:** o servidor recusa (`422`) e o ecrã mostra a mensagem.
- **3a. Evento sem autor:** um login falhado aparece como "Desconhecido" e uma conta criada na linha de comandos como "Sistema".
- **3b. Evento com mais de 90 dias:** já não tem IP (RNF-13).

### Regras de negócio

- Cada alteração de dados e cada início de sessão grava um evento na mesma transação da alteração: não há alteração sem evento nem evento sem alteração ([ADR-0017](../adr/0017-auditoria-na-transacao-de-cada-alteracao.md)).
- A auditoria só se acrescenta: ninguém a edita nem a apaga pela app. A única alteração é o job diário que tira o IP às linhas com mais de 90 dias.
- Nunca guarda palavras-passe, hashes nem tokens. De um login falhado guarda o IP e a conta, se o e-mail existir, mas não o que foi escrito.
