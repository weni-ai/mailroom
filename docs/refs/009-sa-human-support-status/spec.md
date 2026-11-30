# Product Spec: Atendimento humano visível no Shopping Assistant (tag, marcos, horário, status de leitura e nome do atendente)

**Spec Branch**: `009-sa-human-support-status`  
**Created**: 2026-11-03  
**Status**: Draft  <!-- Draft | Clarified | Reviewed | Ratified -->
**Input**: User description: "Vamos criar uma nova spec, ela se dá através do Shopping Assistant ter uma melhor experiência e mais clara para o shopper quando um atendimento humano está aberto. Hoje ele precisa que o agente informe que está encaminhando para um atendente humano; nessa spec vamos explorar componentes visuais no SA para isso, além também de informarmos ao shopper status de leitura da msg, de quando o atendente leu sua msg. Ao iniciar uma transferência de atendimento humano, uma tag no topo do chat em verde vai ficar à mostra informando que está em atendimento humano aberto, e uma tag no chat informa que o atendimento humano foi iniciado em uma determinada hora. Após isso as msgs que o shopper manda podem ter um status de leitura que são representados por dois ticks abaixo da msg junto da informação da hora. As msgs enviadas pelo atendente, se ele tiver seu nome configurado na plataforma CX, irão aparecer nas msgs, no topo. Quando o atendimento é encerrado, a tag superior verde some, e uma na cor cinza fica no histórico do chat informando que o atendimento foi encerrado junto da hora; a partir disso as msgs do shopper não têm mais status de leitura. A informação de horário sempre vai aparecer, para os agentes e do shopper, estando em atendimento humano aberto ou não. Mais detalhes de regras e semântica estão na mensagem da Natali."

**Fontes**:

- Descrição do PM (Matheus Soares, 2026-11-03) e três prints do protótipo, guardados em `assets/`:
  - `assets/01-inicio-atendimento-humano.png`: tag no cabeçalho, marco de início e "Julia está digitando";
  - `assets/02-durante-atendimento-humano.png`: nome do atendente, horário e status de leitura;
  - `assets/03-fim-atendimento-humano.png`: marco de fim, sem a tag no cabeçalho.
- Mensagem da Natali Gonzales no Slack (2026-11-03), "Horário e status de leitura": [link](https://vtex.slack.com/archives/D081HEFNYAW/p1793730827941549).
- Comentário do Kallil Souza dos Santos (trio), encaminhado pelo Paulo Bernardo no Slack em 2026-11-24, pedindo uma configuração no Live Desk para desativar a confirmação de leitura: [link](https://vtex.slack.com/archives/D080GMYDY3B/p1795553602648089). Emenda decidida pelo PM em 2026-11-24 (Clarifications, Q52 a Q65).
- Comportamento atual observado no produto em 2026-11-03: submódulos `webchat-react` (2.4.1), `weni-webchat-socket` (3.14.0), `courier` e `retail-setup`.

## Overview & Problem Statement

**Termos usados nesta spec**:

| Termo | O que significa |
|---|---|
| Atendimento humano | Período em que a conversa do shopper está com o atendimento humano do Live Desk: começa na transferência, inclusive enquanto a conversa espera na fila, e termina quando o atendimento é encerrado. |
| Agente de IA | O ator **Assistente** (AI agent) do catálogo de papéis: o agente que responde o shopper, governado pelo Nexus. |
| Agente do Live Desk | O ator **Agente** (Human agent) do catálogo de papéis: o membro do Live Desk que assume a conversa, governado pelo Engage. |
| Modo IA | Qualquer momento fora de um atendimento humano: o shopper fala com o agente de IA. |
| Tag do cabeçalho | Etiqueta verde "Atendimento humano" no topo do chat, visível enquanto o atendimento humano está aberto. |
| Marco | Etiqueta centralizada no meio das mensagens, que registra o início ("Encaminhado para atendente · 14:34", verde) ou o fim ("Atendimento humano encerrado · 14:41", cinza) de um atendimento humano. |
| Status da mensagem | Ícone ao lado do horário, nas mensagens do shopper enviadas durante o atendimento humano: Enviando, Enviada, Entregue ou Lida. |
| Confirmação de leitura | Configuração do Live Desk, por projeto, que decide se o shopper pode ver o status Lida. Vem ativada por padrão para todos os projetos, e o Moderador pode desativá-la. Desativada, as mensagens do shopper chegam até Entregue e nunca aparecem como Lida. |

**Comportamento atual (observado no produto em 2026-11-03):**

- O Shopping Assistant não mostra nada quando a conversa vai para o atendimento humano. Não há tag, marco, aviso de início ou de fim.
- As mensagens do Agente do Live Desk aparecem iguais às do agente de IA, sem nome, papel ou foto.
- Nenhuma mensagem mostra horário, de nenhum autor.
- As mensagens do shopper mostram só um relógio enquanto enviam e um ícone vermelho se o envio falha, sem ação de tentar de novo. Não existe status de enviada, entregue ou lida.
- O indicador de digitação é de três pontos, sem texto e sem nome. Ele é o mesmo para o agente de IA e para o Agente do Live Desk. O agente de IA também tem um indicador de "pensando" com textos que mudam.
- Para o shopper saber que foi transferido, o agente de IA precisa avisar na conversa (por exemplo, "Vou te encaminhar agora, tudo bem?"). Nada indica quando o atendimento termina.
- O histórico da conversa volta quando o shopper recarrega a página no mesmo navegador. Ele não distingue mensagens do agente de IA e do Agente do Live Desk, nem marca o início e o fim de atendimentos.
- Só uma aba do navegador fica ativa por vez ("Você já está logado em outra sessão", com "Usar aqui").

**Problema:**

- O shopper não sabe se está falando com o agente de IA ou com uma pessoa, nem quando o atendimento humano começou ou terminou.
- Enquanto espera na fila, o shopper não sabe se a mensagem chegou ou se alguém já leu, e tende a repetir mensagens ou abandonar a conversa.
- Sem horário, o shopper não sabe há quanto tempo mandou uma mensagem ou recebeu uma resposta.
- Sem o nome, o shopper não sabe quem está atendendo nem percebe quando outra pessoa assume.
- O merchant pode não querer que o shopper veja a leitura: um "Lida" sem resposta pode passar a impressão de que o atendimento está lento ou de que o shopper foi ignorado, enquanto o Agente do Live Desk procura uma informação, valida um dado ou atende em paralelo.

**Por que agora:** o protótipo foi validado pelo trio (prints e regras da Natali, 2026-11-03), e o atendimento humano no Shopping Assistant depende hoje só da mensagem do agente de IA para avisar o shopper. Em 2026-11-24, o trio pediu que o merchant possa desativar a confirmação de leitura no Live Desk, ativada por padrão no lançamento.

## Jobs-to-be-Done

- Quando minha conversa é transferida para uma pessoa, eu (shopper) quero ver claramente que estou em atendimento humano, para saber com quem estou falando.
- Quando estou esperando o atendente, eu quero saber se minha mensagem chegou e se ela foi lida, para não repetir nem desistir.
- Quando o atendente está escrevendo, eu quero ver quem é e que ele está digitando, para esperar a resposta.
- Quando o atendimento termina, eu quero ver que ele terminou e a que horas, para saber que voltei a falar com o agente de IA.
- Em qualquer momento, eu quero ver o horário de cada mensagem, para entender a sequência da conversa.
- Quando meu atendimento humano precisa de tempo para procurar uma informação ou atender em paralelo, eu (merchant) quero poder esconder do shopper que a mensagem foi lida, para não passar a impressão de atendimento lento nem de que o shopper foi ignorado.

## Scope

**In scope:**

- Shopping Assistant, em todos os canais, sem ação obrigatória do merchant.
- Tag verde "Atendimento humano" no cabeçalho, do início ao fim do atendimento humano, em todas as telas do chat.
- Marco verde de início e marco cinza de fim no meio das mensagens, cada um com o horário.
- Horário em todas as mensagens em balão ou cartão, de todos os autores, no modo IA e no atendimento humano, com agrupamento por autor e minuto.
- Status das mensagens do shopper enviadas durante o atendimento humano: Enviando, Enviada, Entregue e Lida.
- Primeiro nome do Agente do Live Desk no topo das mensagens dele.
- Indicador de digitação do Agente do Live Desk com o nome ("Julia está digitando").
- Permanência de marcos, nomes, status e horários no histórico da conversa.
- Configuração de confirmação de leitura no Live Desk: por projeto, ativada por padrão, que o Moderador pode desativar, e o efeito dela no status das mensagens do shopper no Shopping Assistant. A tela da configuração (nome, posição e textos) é definida pelo Engage; esta spec define o comportamento de produto.

**Out of scope:**

- WhatsApp. O canal continua como hoje.
- Estado de falha com texto ou ação de tentar de novo ("Não enviada · Tentar de novo"). A falha de envio continua como hoje: ícone vermelho, sem ação.
- Mudanças no texto do campo de mensagem. Ele continua o configurado pelo merchant no canal, nos dois modos.
- Mudanças na mensagem do agente de IA que anuncia a transferência. Ela continua como hoje, governada pelo Nexus.
- Mudanças na tela do modo de voz.
- Mudanças no botão flutuante do chat fechado, na prévia de mensagem nova e no contador de não lidas.
- Mudanças na tela do Live Desk (squad Engage), exceto a configuração de confirmação de leitura.
- Foto ou avatar do Agente do Live Desk.
- Configurações novas para o merchant em qualquer tela (VTEX CX App, Integrations, Connect, Live Desk), exceto a configuração de confirmação de leitura no Live Desk.
- Efeito da configuração de confirmação de leitura no WhatsApp: o WhatsApp continua como hoje.
- Configuração de confirmação de leitura por canal de Shopping Assistant: ela vale por projeto.
- Pesquisa de satisfação ou avaliação ao fim do atendimento.

**Platforms & layouts:**

- Janela flutuante (desktop): in scope.
- Tela cheia (chat expandido): in scope.
- Mobile (o chat ocupa a largura toda): in scope.
- Modo embutido na página: in scope.
- Subtelas do chat (carrinho, catálogo, detalhes do produto, lista): in scope só para a tag do cabeçalho, que continua visível.
- Modo de voz: out of scope. A tela de voz continua como hoje; os elementos desta spec aparecem nas mensagens quando o shopper volta para o chat em texto.
- Teste do merchant no onboarding ("Ao vivo") e pré-visualização ("Pré-visualização"): mostram o horário das mensagens e, fora isso, continuam como hoje. Nesses estados não há atendimento humano, então a tag "Atendimento humano" nunca aparece junto delas.

## Roles & Permissions

A feature não cria papéis. Ela cria uma configuração no Live Desk, a confirmação de leitura, que só o Moderador e o Suporte alteram. Os papéis do Connect não ganham nenhuma outra ação nova (`.specify/context/roles.md`, seções 1.2 e 3).

| Action | Shopper | Agente do Live Desk (Agente) | Agente de IA (Assistente) | Merchant previewing | Moderador, Suporte, Contribuidor, Visualizador, Atendimento humano, Marketing (Connect) |
|---|---|---|---|---|---|
| Ver tag, marcos, horários, status e nome do Agente na própria conversa | Yes | Não se aplica: o Live Desk só ganha a configuração de confirmação de leitura | Não se aplica | Só os horários, porque não há atendimento humano no teste nem na pré-visualização | Não se aplica: não usam o widget como shopper |
| Fazer as mensagens do shopper virarem Lida | No | Yes, ao abrir a conversa no Live Desk, sem ação nova, e só com a confirmação de leitura ativada | No | No | No |
| Ter o primeiro nome mostrado ao shopper | Não se aplica | Yes, quando tem nome configurado no perfil da plataforma | Não se aplica: as mensagens do agente de IA continuam sem nome | Não se aplica | Não se aplica |
| Ligar ou desligar tag, marcos, horário, nome do Agente, indicador de digitação ou os status Enviando, Enviada e Entregue | No access | No access | No access | No access | No access (não existe configuração para esses elementos) |
| Ligar ou desligar o status Lida (confirmação de leitura) | No access | No access | No access | No access | Ver tabela abaixo |

**Configuração de confirmação de leitura no Live Desk** (papéis de projeto do Connect; Suporte é a equipe interna da VTEX):

| Action | Moderador | Suporte | Contribuidor | Visualizador | Atendimento humano | Marketing | Shopper | Merchant previewing |
|---|---|---|---|---|---|---|---|---|
| Ver a configuração e o valor atual | Yes | Yes | No access (oculta) | No access (oculta) | No access (oculta) | No access (oculta) | No access | No access |
| Ativar ou desativar a configuração | Yes | Yes | No access (oculta) | No access (oculta) | No access (oculta) | No access (oculta) | No access | No access |

- **Shopper**: vê só a própria conversa, no navegador em que ela está, como hoje. Não vê a configuração nem sabe se a leitura está ativada ou desativada (FR-051).
- **Unauthorized experience**: nos elementos que o shopper vê, não se aplica: não existe ação restrita por papel, e ninguém vê os elementos de uma conversa que não é a sua. Na configuração de confirmação de leitura, os papéis sem acesso (Contribuidor, Visualizador, Atendimento humano e Marketing) não veem a configuração no Live Desk: ela fica oculta (Clarifications, Q63).
- **Role or permission changed during the session**: não se aplica ao shopper, que não tem papel. Se o papel do Agente do Live Desk muda durante um atendimento, o que acontece no Live Desk segue as regras do Engage; para o shopper, os elementos desta spec seguem os eventos do atendimento (mensagens, leitura, digitação e fim), sem mudança. Se o papel de quem está com a tela da configuração aberta muda (por exemplo, deixa de ser Moderador), o salvamento é recusado com a mensagem padrão de permissão do Live Desk e a configuração continua como estava; na próxima vez que a tela é aberta, o controle não aparece mais (Clarifications, Q64).
- **Concurrency between users**: se dois Moderadores salvam valores diferentes ao mesmo tempo, vale o último valor salvo, e o outro vê o valor atualizado na próxima vez que abre a tela, sem aviso de conflito (Clarifications, Q65).

## Product Requirements Vision

### User Journey 1 - Ver que a conversa foi para o atendimento humano e quando terminou (Priority: P1)

**Acting role**: Shopper; o Agente do Live Desk encerra o atendimento.

1. O shopper conversa com o agente de IA. O cabeçalho não tem tag. Cada mensagem mostra o horário.
2. O agente de IA avisa que vai transferir, como hoje, e a conversa vai para o atendimento humano.
3. Em até 2 segundos, o cabeçalho mostra a tag verde "Atendimento humano", e o chat mostra, logo depois da última mensagem, o marco verde "Encaminhado para atendente · 14:34", com o horário da transferência.
4. Enquanto espera na fila, a tag continua. Quando um Agente do Live Desk aceita a conversa, nenhum marco novo aparece; o nome dele aparece no indicador de digitação e nas mensagens (Journey 3).
5. Se a conversa passa para outro Agente do Live Desk ou para outra fila, nenhum marco novo aparece; as próximas mensagens mostram o nome do novo Agente.
6. O shopper abre o carrinho ou um produto: a tag continua no cabeçalho dessas telas.
7. O Agente do Live Desk encerra o atendimento (ou ele é encerrado na fila, sem nenhum Agente aceitar). Em até 2 segundos, a tag some e o chat mostra o marco cinza "Atendimento humano encerrado · 14:41", com o horário do fim.
8. A partir daí, o shopper volta a falar com o agente de IA. As mensagens novas dele mostram só o horário, sem status.
9. Se houver outro atendimento humano mais tarde na mesma conversa, ele ganha os próprios marcos de início e de fim, em ordem.

**Why this priority**: é o que resolve a dúvida principal do shopper (estou falando com uma pessoa?) e dá contexto aos outros elementos.

**Independent Test**: transferir uma conversa de teste para o Live Desk, conferir a tag e o marco de início com o horário da transferência, encerrar no Live Desk e conferir que a tag some e o marco de fim aparece com o horário do encerramento.

**Acceptance Scenarios**:

1. **Given** um shopper falando com o agente de IA, **When** a conversa é transferida para o atendimento humano, **Then** em até 2 segundos o cabeçalho mostra "Atendimento humano" em verde e o chat mostra "Encaminhado para atendente · HH:MM" com o horário da transferência.
2. **Given** a conversa na fila, sem Agente, **When** o shopper olha o chat, **Then** a tag e o marco de início já estão visíveis.
3. **Given** a conversa na fila, **When** um Agente do Live Desk aceita, **Then** nenhum marco novo aparece.
4. **Given** um atendimento com a Julia, **When** a conversa é transferida para o Pedro, **Then** nenhum marco novo aparece e as próximas mensagens mostram "Pedro".
5. **Given** um atendimento aberto, **When** o Agente do Live Desk encerra, **Then** em até 2 segundos a tag some e o chat mostra "Atendimento humano encerrado · HH:MM" em cinza.
6. **Given** um atendimento na fila, **When** ele é encerrado sem nenhum Agente aceitar, **Then** acontece o mesmo encerramento do cenário 5.
7. **Given** o shopper na tela do carrinho durante um atendimento, **When** ele olha o cabeçalho, **Then** a tag "Atendimento humano" está visível.
8. **Given** o shopper na tela do carrinho, **When** o atendimento termina, **Then** a tag some na hora, e o marco de fim está no lugar quando ele volta para as mensagens.
9. **Given** dois atendimentos humanos na mesma conversa, **When** o shopper rola o histórico, **Then** cada atendimento tem os próprios marcos de início e de fim, em ordem.
10. **Given** um aviso verde de carrinho logo antes ou logo depois de um marco, **When** o chat mostra os dois, **Then** o marco MUST NOT ser juntado ao aviso de carrinho.
11. **Given** o teste do merchant no onboarding ("Ao vivo"), **When** o merchant usa o chat, **Then** a tag "Atendimento humano" MUST NOT aparecer.

---

### User Journey 2 - Saber se a mensagem chegou e foi lida (Priority: P1)

**Acting role**: Shopper; o Agente do Live Desk lê as mensagens; o Moderador (ou o Suporte) liga ou desliga a confirmação de leitura.

1. Durante o atendimento humano, o shopper manda uma mensagem. Abaixo do balão, à direita, aparece o horário e um relógio (Enviando).
2. Quando a plataforma recebe a mensagem, o ícone vira ✓ (Enviada).
3. Quando a mensagem chega ao atendimento humano, inclusive enquanto a conversa espera na fila, o ícone vira ✓✓ cinza (Entregue).
4. Com a confirmação de leitura ativada (o padrão), quando um Agente do Live Desk abre a conversa, todas as mensagens Entregue viram ✓✓ azul (Lida) juntas, em até 2 segundos.
5. Com a confirmação de leitura ativada, enquanto o Agente está com a conversa aberta na tela, cada mensagem nova vira Lida assim que chega. Se ele sai da conversa, as novas ficam Entregue até ele abrir de novo.
6. Quando o atendimento termina, cada mensagem enviada durante ele fica com o último status que alcançou. Uma mensagem que ficou Entregue continua Entregue.
7. Fora do atendimento humano, as mensagens do shopper mostram só o horário, além do relógio enquanto enviam e do ícone vermelho se o envio falha, como hoje.
8. Com a confirmação de leitura desativada pelo merchant no Live Desk, as mensagens do shopper seguem os passos 1 a 3 e ficam Entregue (✓✓ cinza): o status Lida nunca aparece, mesmo que o Agente abra a conversa. O shopper não vê nenhum aviso nem diferença além da ausência do Lida.
9. Quando o Moderador muda a configuração com um atendimento aberto, a mudança vale na hora, em até 2 segundos. As mensagens que já estavam Lida continuam Lida. As mensagens seguintes seguem a nova configuração. Se a configuração é reativada, as mensagens que ficaram Entregue enquanto ela estava desativada continuam Entregue, e só as mensagens recebidas depois da reativação seguem os passos 4 e 5.

**Why this priority**: é o que tira a ansiedade da espera e evita mensagens repetidas.

**Independent Test**: no atendimento humano de teste, mandar mensagens com a conversa na fila (conferir Entregue), abrir a conversa no Live Desk (conferir Lida em todas), mandar outra com a conversa aberta (conferir Lida na hora), encerrar e conferir que os status não mudam mais. Depois, com a confirmação de leitura desativada no Live Desk, mandar mensagens, abrir a conversa e conferir que elas ficam Entregue; reativar e conferir que só as mensagens recebidas depois voltam a virar Lida.

**Acceptance Scenarios**:

1. **Given** um atendimento humano aberto, **When** o shopper manda uma mensagem, **Then** ela passa por Enviando, Enviada e Entregue, com o horário ao lado do ícone.
2. **Given** a confirmação de leitura ativada e mensagens Entregue com a conversa na fila, **When** um Agente do Live Desk abre a conversa, **Then** todas viram Lida juntas, em até 2 segundos.
3. **Given** a confirmação de leitura ativada e o Agente com a conversa aberta, **When** o shopper manda uma mensagem, **Then** ela vira Lida assim que chega.
4. **Given** o Agente saiu da conversa, **When** o shopper manda uma mensagem, **Then** ela fica Entregue até o Agente abrir a conversa de novo.
5. **Given** uma mensagem Entregue, **When** o atendimento termina sem o Agente abrir a conversa, **Then** ela continua Entregue no histórico.
6. **Given** o modo IA, **When** o shopper manda uma mensagem, **Then** ela mostra só o horário, o relógio enquanto envia e o ícone de falha de hoje, e MUST NOT mostrar ✓ nem ✓✓.
7. **Given** mensagens enviadas antes do marco de início, **When** o atendimento começa, **Then** elas MUST NOT ganhar status.
8. **Given** um Live Desk que não confirmou a leitura, **When** o shopper olha a mensagem, **Then** ela MUST NOT aparecer como Lida.
9. **Given** uma mensagem Lida, **When** qualquer evento acontece depois, **Then** ela MUST NOT voltar para Entregue.
10. **Given** uma mensagem que falha durante o atendimento, **When** o shopper olha o chat, **Then** ela mostra o ícone vermelho de hoje, sem texto nem ação.
11. **Given** um projeto no lançamento da feature, **When** o atendimento humano começa, **Then** a confirmação de leitura está ativada, sem que o merchant precise fazer nada, inclusive nos projetos que já têm atendimento aberto.
12. **Given** a confirmação de leitura desativada e mensagens Entregue, **When** um Agente do Live Desk abre a conversa, **Then** as mensagens continuam Entregue e MUST NOT virar Lida.
13. **Given** a confirmação de leitura desativada e o Agente com a conversa aberta, **When** o shopper manda uma mensagem, **Then** ela passa por Enviando, Enviada e Entregue e fica Entregue, com o horário ao lado do ícone.
14. **Given** um atendimento aberto com mensagens Lida, **When** o Moderador desativa a confirmação de leitura, **Then** em até 2 segundos as mensagens já Lida continuam Lida, e as mensagens seguintes ficam Entregue.
15. **Given** a confirmação de leitura desativada e mensagens Entregue, **When** o Moderador reativa a configuração, **Then** essas mensagens MUST continuar Entregue, e só as mensagens recebidas depois da reativação seguem a regra de leitura do cenário 2 e do cenário 3.
16. **Given** a confirmação de leitura desativada, **When** o shopper olha o chat, **Then** ele MUST NOT ver aviso, texto ou ícone que indique que a leitura está desativada, e tag, marcos, horário, nome do Agente e indicador de digitação MUST aparecer como com a configuração ativada.
17. **Given** um Contribuidor, Visualizador, Atendimento humano ou Marketing do projeto, **When** abre o Live Desk, **Then** a configuração de confirmação de leitura MUST NOT aparecer para ele.
18. **Given** dois Moderadores que salvam valores diferentes ao mesmo tempo, **When** os dois salvam, **Then** vale o último valor salvo.
19. **Given** um usuário que deixou de ser Moderador com a tela da configuração aberta, **When** ele tenta salvar, **Then** o salvamento é recusado com a mensagem padrão de permissão do Live Desk e a configuração continua como estava.

---

### User Journey 3 - Ver quem está atendendo e quando ele está digitando (Priority: P2)

**Acting role**: Shopper; o Agente do Live Desk digita e responde.

1. O Agente do Live Desk começa a digitar. Em até 2 segundos, o chat mostra o balão com três pontos e, abaixo dele, "Julia está digitando" (ou "Atendente está digitando", se ele não tem nome configurado).
2. Os indicadores de "pensando" do agente de IA não aparecem durante o atendimento humano.
3. A mensagem do Agente chega: o indicador some, e o balão mostra "Julia" em destaque no topo, o texto e, abaixo, à esquerda, o horário, sem ícone.
4. Se o Agente para de digitar sem enviar, o indicador some em até 10 segundos.
5. Mensagens seguidas do mesmo Agente mostram o nome só na primeira. Depois de uma mensagem do shopper, o nome aparece de novo.
6. Cada mensagem guarda o nome do momento em que foi enviada, mesmo que o Agente mude o nome depois ou que os dados dele sejam excluídos.

**Why this priority**: torna o atendimento pessoal e mostra que alguém está respondendo, mas depende da Journey 1 para fazer sentido.

**Independent Test**: com um Agente com nome configurado, digitar no Live Desk e conferir "Nome está digitando"; enviar duas mensagens seguidas e conferir o nome só na primeira; repetir com um Agente sem nome.

**Acceptance Scenarios**:

1. **Given** um Agente "Julia" no atendimento, **When** ela digita, **Then** em até 2 segundos o chat mostra os três pontos e "Julia está digitando".
2. **Given** um Agente sem nome configurado, **When** ele digita, **Then** o chat mostra "Atendente está digitando", e as mensagens dele aparecem sem nome.
3. **Given** a Julia digitando, **When** a mensagem dela chega, **Then** o indicador some e o balão mostra "Julia" no topo.
4. **Given** a Julia digitando, **When** ela para sem enviar, **Then** o indicador some em até 10 segundos.
5. **Given** três mensagens seguidas da Julia, **When** o shopper olha o chat, **Then** só a primeira mostra "Julia".
6. **Given** mensagens antigas da Julia, **When** ela muda o nome no perfil para "Juliana", **Then** as mensagens antigas continuam com "Julia" e as novas mostram "Juliana".
7. **Given** um atendimento humano aberto, **When** o Agente digita, **Then** os indicadores de "pensando" do agente de IA MUST NOT aparecer.
8. **Given** uma mensagem do Agente, **When** o shopper olha o balão, **Then** ele MUST NOT mostrar sobrenome, foto, e-mail ou qualquer dado além do primeiro nome.
9. **Given** o modo IA, **When** o agente de IA responde, **Then** as mensagens dele continuam sem nome, como hoje.
10. **Given** um Agente com um primeiro nome que não cabe na largura do balão no mobile, **When** ele manda uma mensagem, **Then** o nome aparece numa linha só, cortado com reticências.

---

### User Journey 4 - Ver o horário de todas as mensagens (Priority: P2)

**Acting role**: Shopper.

1. Em qualquer modo, cada mensagem em balão ou cartão (texto, mídia, produtos, listas e botões), do shopper, do agente de IA ou do Agente do Live Desk, mostra o horário abaixo do balão: à direita nas do shopper, à esquerda nas outras.
2. Em pt e es, o horário é em 24 horas ("14:32"); em en, em 12 horas ("2:32 PM"). O horário é o do fuso do dispositivo do shopper.
3. Mensagens e marcos de outro dia mostram data e hora: "02/11 · 14:32" em pt e es, "11/02 · 2:32 PM" em en.
4. Mensagens seguidas do mesmo autor no mesmo minuto mostram horário e status só na última do grupo. Shopper, agente de IA e cada Agente do Live Desk são autores diferentes.
5. Uma resposta do agente de IA que aparece aos poucos ganha o horário quando termina.
6. Os avisos verdes de carrinho ("adicionado ao carrinho") não ganham horário.

**Why this priority**: vale para toda conversa, mas o ganho maior está no atendimento humano, coberto pelas Journeys 1 a 3.

**Independent Test**: numa conversa no modo IA, conferir o horário em mensagens de texto, produto e lista dos dois lados; mandar três mensagens no mesmo minuto e conferir o horário só na última; trocar o idioma para en e conferir o formato de 12 horas.

**Acceptance Scenarios**:

1. **Given** o modo IA, **When** o agente de IA responde com um cartão de produto, **Then** o cartão mostra o horário abaixo, à esquerda.
2. **Given** o shopper manda três mensagens no mesmo minuto, **When** ele olha o chat, **Then** só a última mostra o horário (e o status, se houver).
3. **Given** o shopper e a Julia mandando mensagens no mesmo minuto, intercaladas, **When** o shopper olha o chat, **Then** cada mensagem mostra o horário, porque o autor muda.
4. **Given** o widget em en, **When** uma mensagem chega às 14:32, **Then** ela mostra "2:32 PM".
5. **Given** uma mensagem de ontem no histórico, **When** o shopper abre o chat, **Then** ela mostra "02/11 · 14:32" (pt e es) ou "11/02 · 2:32 PM" (en).
6. **Given** uma resposta do agente de IA aparecendo aos poucos, **When** ela ainda não terminou, **Then** ela MUST NOT mostrar horário.
7. **Given** um aviso de "adicionado ao carrinho", **When** ele aparece, **Then** ele MUST NOT mostrar horário.

---

### User Journey 5 - Voltar à conversa e manter tudo no lugar (Priority: P3)

**Acting role**: Shopper.

1. O shopper recarrega a página, fecha e abre o chat, ou usa "Usar aqui" em outra aba. O histórico volta com marcos, nomes, status e horários iguais aos de antes.
2. Se a conexão cai, a mensagem que ele mandou fica Enviando até reconectar. Ao reconectar, status, tag e marcos se atualizam para o estado real. Se o atendimento terminou enquanto ele estava offline, o marco de fim aparece com o horário em que terminou.
3. Com o chat fechado, o botão flutuante, a prévia de mensagem nova e o contador de não lidas continuam como hoje, sem nome. Ao abrir, a tag, os marcos e os nomes já estão no lugar.
4. Uma mudança de status, um marco ou o indicador de digitação nunca muda o foco nem o texto que o shopper está digitando. O status muda no lugar, sem mexer na rolagem.

**Why this priority**: garante que as Journeys 1 a 4 não se percam, mas é usada com menos frequência.

**Independent Test**: com um atendimento aberto e mensagens Lida, recarregar a página e conferir tudo igual; derrubar a rede, encerrar o atendimento no Live Desk, reconectar e conferir o marco de fim com o horário certo.

**Acceptance Scenarios**:

1. **Given** um atendimento com marcos, nomes e status, **When** o shopper recarrega a página, **Then** tudo volta igual.
2. **Given** o shopper offline, **When** o atendimento termina e ele reconecta, **Then** a tag some e o marco de fim aparece com o horário do encerramento.
3. **Given** o shopper offline, **When** ele manda uma mensagem, **Then** ela fica Enviando até reconectar.
4. **Given** o chat fechado, **When** a Julia manda uma mensagem, **Then** a prévia e o contador aparecem como hoje, sem o nome.
5. **Given** o shopper digitando, **When** uma mensagem vira Lida ou um marco aparece, **Then** o foco e o texto digitado MUST NOT mudar.
6. **Given** o shopper rolando o histórico para cima, **When** uma mensagem antiga muda de status, **Then** a rolagem MUST NOT mudar.
7. **Given** o shopper numa subtela, **When** a Julia manda mensagem e lê as dele, **Then** a subtela MUST NOT ser interrompida, e ao voltar ele vê tudo atualizado, na ordem em que aconteceu.

---

### Functional Requirements

**Tag do cabeçalho**

- **FR-001**: Quando a conversa é transferida para o atendimento humano, inclusive enquanto espera na fila, o cabeçalho MUST mostrar a tag verde "Atendimento humano".
- **FR-002**: A tag MUST ficar visível em todas as telas do chat, inclusive nas subtelas (carrinho, catálogo, detalhes do produto, lista), até o atendimento terminar.
- **FR-003**: A tag MUST sumir quando o atendimento termina, inclusive quando ele é encerrado na fila sem nenhum Agente aceitar.
- **FR-004**: O teste do merchant no onboarding ("Ao vivo") e a pré-visualização ("Pré-visualização") MUST mostrar o horário das mensagens (FR-010) e, fora isso, MUST continuar como hoje.

**Marcos**

- **FR-005**: Na transferência, o chat MUST mostrar, depois da última mensagem, o marco verde "Encaminhado para atendente · HH:MM", com o horário da transferência.
- **FR-006**: No encerramento, o chat MUST mostrar o marco cinza "Atendimento humano encerrado · HH:MM", com o horário do encerramento. Vale também para o encerramento na fila sem Agente.
- **FR-007**: A aceitação da conversa por um Agente e a transferência entre Agentes ou filas MUST NOT gerar marco.
- **FR-008**: Cada atendimento humano da mesma conversa MUST ter os próprios marcos de início e de fim, em ordem.
- **FR-009**: Marcos MUST NOT ser juntados com os avisos de carrinho nem entre si.

**Horário**

- **FR-010**: Toda mensagem em balão ou cartão (texto, mídia, produtos, listas e botões), do shopper, do agente de IA e do Agente do Live Desk, enviada a partir do lançamento, MUST mostrar o horário, no modo IA e no atendimento humano. Mensagens de antes do lançamento que já estão no histórico MUST continuar como hoje, sem horário, nome ou status.
- **FR-011**: O horário MUST aparecer abaixo do balão: à direita, seguido do ícone de status quando houver, nas mensagens do shopper; à esquerda, sem ícone, nas do agente de IA e do Agente do Live Desk.
- **FR-012**: Em pt e es, o horário MUST ser em 24 horas ("14:32"); em en, em 12 horas ("2:32 PM"). O fuso MUST ser o do dispositivo do shopper.
- **FR-013**: Mensagens e marcos de um dia diferente do dia atual MUST mostrar data e hora: "02/11 · 14:32" em pt e es; "11/02 · 2:32 PM" em en.
- **FR-014**: Mensagens seguidas do mesmo autor no mesmo minuto MUST mostrar horário e status só na última do grupo. Shopper, agente de IA e cada Agente do Live Desk são autores diferentes. A última do grupo mostra o próprio status.
- **FR-015**: Uma resposta do agente de IA que aparece aos poucos MUST ganhar o horário só quando termina.
- **FR-016**: Os avisos de carrinho MUST NOT mostrar horário.

**Status da mensagem**

- **FR-017**: Só as mensagens do shopper enviadas depois do marco de início e antes do marco de fim MUST ter status.
- **FR-018**: O status MUST seguir esta sequência:
  - *Enviando* (relógio): até a plataforma receber a mensagem;
  - *Enviada* (✓ cinza): a plataforma recebeu;
  - *Entregue* (✓✓ cinza): a mensagem chegou ao atendimento humano, inclusive na fila;
  - *Lida* (✓✓ azul): um Agente do Live Desk abriu a conversa com a mensagem.
- **FR-019**: Com a confirmação de leitura ativada (FR-047), quando um Agente do Live Desk abre a conversa, todas as mensagens Entregue MUST virar Lida. Enquanto ele está com a conversa aberta na tela, cada mensagem nova MUST virar Lida assim que chega. Fora disso, as mensagens novas MUST ficar Entregue. Com a confirmação de leitura desativada, vale a FR-048.
- **FR-020**: Uma mensagem MUST NOT aparecer como Lida sem a confirmação de leitura do Live Desk nem com a confirmação de leitura desativada (FR-048), e MUST NOT voltar a um status anterior.
- **FR-021**: Depois do encerramento, cada mensagem enviada durante o atendimento MUST manter o último status que alcançou, sem mudar mais.
- **FR-022**: No modo IA, as mensagens do shopper MUST mostrar o horário, o relógio enquanto enviam e o ícone vermelho de falha de hoje, e MUST NOT mostrar ✓ ou ✓✓.
- **FR-023**: Uma falha de envio, em qualquer modo, MUST aparecer como hoje: ícone vermelho, sem texto e sem ação de tentar de novo.
- **FR-024**: Uma mensagem enviada no momento em que o atendimento termina MUST seguir a ordem no chat: se aparece antes do marco de fim, tem status; se aparece depois, vai para o agente de IA e não tem status.

**Nome do Agente do Live Desk**

- **FR-025**: As mensagens do Agente do Live Desk MUST mostrar, no topo do balão, o primeiro nome configurado no perfil dele na plataforma, numa linha só. Um nome que não cabe na largura do balão MUST ser cortado com reticências ("Maximilian…").
- **FR-026**: O nome MUST aparecer só na primeira mensagem de cada sequência seguida do mesmo Agente.
- **FR-027**: Quando o Agente não tem nome configurado, as mensagens dele MUST aparecer sem nome.
- **FR-028**: Cada mensagem MUST manter o nome do momento em que foi enviada, mesmo que o Agente mude o nome depois ou que os dados dele sejam excluídos.
- **FR-029**: As mensagens do Agente MUST NOT mostrar sobrenome, foto, avatar, e-mail ou outro dado dele.
- **FR-030**: As mensagens do agente de IA MUST continuar sem nome, como hoje.

**Indicador de digitação**

- **FR-031**: Enquanto o Agente do Live Desk digita, o chat MUST mostrar o balão com três pontos e, abaixo dele, "[Primeiro nome] está digitando", ou "Atendente está digitando" quando ele não tem nome configurado.
- **FR-032**: O indicador MUST sumir quando a mensagem do Agente chega, ou em até 10 segundos depois que ele para de digitar sem enviar.
- **FR-033**: Durante o atendimento humano, os indicadores de "pensando" do agente de IA MUST NOT aparecer. No modo IA, os indicadores do agente de IA MUST continuar como hoje.

**Histórico, conexão e chat fechado**

- **FR-034**: Marcos, nomes, status e horários MUST ficar no histórico da conversa pelo mesmo tempo que ele, e MUST voltar iguais ao recarregar a página, ao reabrir o chat e ao usar "Usar aqui" em outra aba.
- **FR-035**: Ao reconectar, status, tag e marcos MUST se atualizar para o estado real. Um encerramento que aconteceu offline MUST aparecer com o horário em que aconteceu. Uma mensagem enviada offline MUST ficar Enviando até reconectar.
- **FR-036**: O botão flutuante, a prévia de mensagem nova e o contador de não lidas MUST continuar como hoje, sem nome do Agente.
- **FR-037**: Eventos que acontecem enquanto o shopper está numa subtela MUST NOT interromper a subtela, e MUST aparecer nas mensagens, na ordem em que aconteceram, quando ele volta. O fim do atendimento MUST tirar a tag na hora, mesmo na subtela.

**Estabilidade**

- **FR-038**: Mudança de status, marco novo e indicador de digitação MUST NOT mudar o foco nem o texto que o shopper está digitando.
- **FR-039**: A mudança de status MUST acontecer no lugar, sem mexer na rolagem. Marcos e indicador de digitação MUST seguir a mesma regra de rolagem das mensagens novas de hoje.

**O que não muda**

- **FR-040**: O texto do campo de mensagem MUST continuar o configurado pelo merchant no canal, nos dois modos.
- **FR-041**: A mensagem do agente de IA que anuncia a transferência MUST continuar como hoje.
- **FR-042**: A tela do modo de voz MUST continuar como hoje. Os elementos desta spec MUST aparecer nas mensagens quando o shopper volta para o chat em texto.
- **FR-043**: O WhatsApp e a tela do Live Desk MUST continuar como hoje, exceto a configuração de confirmação de leitura (FR-047), que é a única mudança na tela do Live Desk.
- **FR-044**: Nenhuma configuração nova MUST aparecer para o merchant no VTEX CX App, no Integrations nem no Connect, e o lançamento MUST NOT exigir ação do merchant. A única configuração nova é a confirmação de leitura no Live Desk (FR-047 a FR-053), opcional. O comportamento MUST valer para todos os canais de Shopping Assistant.

**Falhas do Live Desk e lançamento**

- **FR-045**: Se o Live Desk fica indisponível ou não informa um evento, as mensagens MUST ficar no último status confirmado, o indicador de digitação MUST NOT aparecer, e a tag MUST continuar até o fim ser confirmado. Nenhuma mensagem de erro nova MUST aparecer para o shopper.
- **FR-046**: Atendimentos humanos já abertos no momento do lançamento MUST mostrar a tag e o status das mensagens novas, sem marco de início retroativo. O marco de fim deles MUST aparecer normalmente.

**Confirmação de leitura (configuração do Live Desk)**

- **FR-047**: O Live Desk MUST ter uma configuração de confirmação de leitura, por projeto, ativada por padrão para todos os projetos no lançamento, inclusive os que já têm atendimento humano aberto. O merchant MUST poder desativá-la e MUST NOT precisar ativá-la.
- **FR-048**: Com a confirmação de leitura desativada, as mensagens do shopper enviadas durante o atendimento humano MUST seguir Enviando, Enviada e Entregue e MUST ficar Entregue. Elas MUST NOT aparecer como Lida, mesmo que o Agente do Live Desk abra a conversa. O horário continua, como na FR-010.
- **FR-049**: A configuração MUST valer para todas as conversas do Shopping Assistant do projeto, abertas ou novas. O WhatsApp MUST continuar como hoje (FR-043).
- **FR-050**: A mudança da configuração MUST valer na hora, inclusive nos atendimentos humanos abertos. As mensagens já Lida MUST continuar Lida, e as mensagens seguintes MUST seguir a nova configuração. Ao reativar, as mensagens que ficaram Entregue enquanto a configuração estava desativada MUST continuar Entregue; só as mensagens recebidas depois da reativação MUST seguir a FR-019.
- **FR-051**: Com a confirmação de leitura desativada, nada além do status Lida MUST mudar: tag, marcos, horário, nome do Agente e indicador de digitação MUST aparecer como com a configuração ativada. O shopper MUST NOT ver o estado da configuração nem aviso, texto ou ícone sobre ela.
- **FR-052**: Só o Moderador e o Suporte MUST poder ver e alterar a configuração. Para Contribuidor, Visualizador, Atendimento humano e Marketing, a configuração MUST ficar oculta. O salvamento de um usuário cujo papel mudou MUST ser recusado com a mensagem padrão de permissão do Live Desk, sem alterar a configuração. Se dois Moderadores salvam valores diferentes ao mesmo tempo, MUST valer o último valor salvo. Uma falha ao salvar MUST deixar a configuração como estava, com o erro no padrão do Live Desk.
- **FR-053**: A configuração MUST estar disponível no Live Desk no lançamento, e a entrega só sai com ela (BD-006). A tela da configuração (nome, posição e textos) é definida pelo Engage.

### Non-Functional Requirements

- **NFR-001**: Cada mudança MUST aparecer para o shopper em até 2 segundos (P95) depois do evento: a tag e o marco de início depois da transferência; o marco de fim depois do encerramento; Lida depois que o Agente abre a conversa; e o indicador de digitação depois que o Agente começa a digitar.
- **NFR-002**: O indicador de digitação MUST sumir em até 10 segundos depois que o Agente para de digitar sem enviar.
- **NFR-003**: Os ícones de status e os marcos MUST ter contraste mínimo de 3:1 com o fundo do chat.
- **NFR-004**: O leitor de tela MUST anunciar o marco de início, o marco de fim e o indicador de digitação quando aparecem, sem mover o foco.
- **NFR-005**: A mudança da configuração de confirmação de leitura MUST valer para as conversas do projeto em até 2 segundos (P95) depois de o merchant salvar.

### Key Entities

- **Atendimento humano**: período da conversa entre a transferência e o encerramento. Tem o horário de início e o de fim. Uma conversa pode ter vários, em ordem.
- **Marco**: registro visível do início ou do fim de um atendimento humano, com o horário. Fica no histórico da conversa.
- **Status da mensagem**: estado de uma mensagem do shopper enviada durante um atendimento humano: Enviando, Enviada, Entregue ou Lida. Só avança. Para de mudar quando o atendimento termina.
- **Autor da mensagem**: shopper, agente de IA ou um Agente do Live Desk específico. Usado para o agrupamento e para o nome.
- **Nome do Agente na mensagem**: primeiro nome do Agente do Live Desk no momento em que a mensagem foi enviada. Fica com a mensagem.
- **Confirmação de leitura**: configuração do projeto, ativada ou desativada, que decide se o status Lida pode aparecer para o shopper. Vale para todas as conversas do Shopping Assistant do projeto.

## Design & Usability Vision

- **Entry points**: o shopper abre o Shopping Assistant no site da loja, em qualquer layout em escopo. Os elementos aparecem sozinhos, conforme a conversa avança. Nenhuma ação nova é exigida do shopper, do Agente do Live Desk ou do merchant. A única ação opcional é do Moderador (ou do Suporte), que pode desativar a confirmação de leitura na tela de configurações do Live Desk, definida pelo Engage.
- **End-to-end flow**: modo IA com horários (Journey 4) → transferência: tag e marco de início (Journey 1) → espera na fila com status Entregue (Journey 2) → o Agente abre: Lida; o Agente digita: "Julia está digitando"; o Agente responde com o nome (Journeys 2 e 3) → encerramento: a tag some e aparece o marco de fim (Journey 1) → modo IA de novo, só com horários. Recarregar, reconectar e trocar de aba mantêm tudo (Journey 5). Com a confirmação de leitura desativada no Live Desk, o passo "o Agente abre: Lida" não acontece: as mensagens ficam Entregue, e o resto do fluxo é igual (Journey 2).
- **States**:
  - *Tag do cabeçalho*: padrão (sem tag, no modo IA); visível (atendimento aberto, na fila ou com Agente). Vazio, carregando, parcial e primeiro uso não se aplicam, porque a tag só tem esses dois estados. Erro e offline: a tag fica como estava até o estado real ser confirmado (FR-035, FR-045). Sem permissão: não se aplica, porque não há permissão envolvida.
  - *Marcos*: início (verde) e fim (cinza), cada um com o horário. Não têm estado de carregando, erro ou vazio: um marco só aparece quando o evento é confirmado. Offline: o marco aparece ao reconectar, com o horário real do evento (FR-035).
  - *Horário*: visível em toda mensagem em balão ou cartão; oculto nas mensagens de um grupo do mesmo autor e minuto, exceto a última; ausente enquanto uma resposta do agente de IA ainda aparece aos poucos.
  - *Status da mensagem*: Enviando, Enviada, Entregue, Lida; falha como hoje. Offline: Enviando até reconectar. Erro do Live Desk: o último status confirmado (FR-045). Com a confirmação de leitura desativada: Enviando, Enviada e Entregue, nunca Lida (FR-048).
  - *Configuração de confirmação de leitura (tela do Live Desk)*: ativada (padrão) ou desativada; oculta para Contribuidor, Visualizador, Atendimento humano e Marketing (FR-052). Salvamento recusado por papel mudado: mensagem padrão de permissão do Live Desk, com a configuração como estava. Os estados de carregando, vazio, parcial, offline, erro de carga e primeiro uso dessa tela seguem os do Live Desk e são definidos pelo Engage (FR-053); esta spec define só o comportamento da configuração. O shopper não tem tela dessa configuração (FR-051).
  - *Nome do Agente*: com nome (primeiro nome no topo do balão) ou sem nome (balão sem rótulo).
  - *Indicador de digitação*: oculto; visível com "[Nome] está digitando" ou "Atendente está digitando". Some quando a mensagem chega ou em até 10 segundos.
  - *Primeiro uso*: a primeira conversa do shopper já mostra horários. Não há tutorial nem aviso de novidade.
- **Defaults**: o chat abre sem tag no cabeçalho, a menos que haja um atendimento aberto. Mensagens novas do shopper no modo IA começam com o relógio e, no atendimento humano, começam em Enviando. O indicador de digitação começa oculto. A confirmação de leitura começa ativada em todos os projetos (FR-047).
- **Multiple instances & context switching**:
  - *Por instância vs. global*: o shopper tem uma conversa por navegador, como hoje. Tag, marcos, status e nomes são da conversa. Só uma aba fica ativa por vez, como hoje.
  - *Troca de instância*: ao usar "Usar aqui" em outra aba, a aba ativa mostra o estado atual da conversa (tag, marcos, status, nomes e horários). Nas subtelas do chat, a tag continua no cabeçalho, e as mensagens se atualizam ao voltar (FR-037).
  - *Eventos em instâncias que não estão sendo vistas*: com o chat fechado, os eventos são aplicados à conversa e aparecem ao abrir. O botão flutuante, a prévia e o contador continuam como hoje (FR-036). Numa subtela, os eventos aparecem nas mensagens ao voltar, na ordem em que aconteceram. Se o Agente ainda estiver digitando quando o shopper volta, o indicador aparece.
  - *Continuidade*: recarregar, reabrir o chat, reconectar e "Usar aqui" trazem tudo igual (FR-034, FR-035). Em outro dispositivo, nada é lembrado, como hoje, porque a conversa segue a sessão do navegador.
  - *Confirmação de leitura*: a configuração é do projeto, não da conversa nem do navegador: vale para todas as conversas do Shopping Assistant do projeto, abertas ou novas (FR-049). Se o shopper está offline, em outra aba, numa subtela ou com o chat fechado quando ela muda, ao voltar ele vê os status no estado real (FR-035, FR-037); o que já era Lida continua Lida (FR-050). Dois Moderadores salvando ao mesmo tempo: vale o último salvamento (FR-052).
- **Interruptions & concurrency**:
  - O shopper manda mensagem enquanto o atendimento termina: vale a ordem em relação ao marco de fim (FR-024).
  - O shopper manda várias mensagens enquanto a conversa está na fila: todas ficam Entregue e viram Lida juntas quando o Agente abre a conversa (FR-019).
  - Transferência entre Agentes durante a conversa: nenhum marco; o nome novo aparece nas próximas mensagens (FR-007, FR-026).
  - O Agente começa a digitar e desiste: o indicador some em até 10 segundos (FR-032).
  - O Moderador desativa a confirmação de leitura com um atendimento aberto: vale na hora; o que já era Lida continua Lida, e as mensagens seguintes ficam Entregue (FR-050).
  - O Moderador reativa a confirmação de leitura: as mensagens que ficaram Entregue continuam Entregue; só as recebidas depois seguem a regra de leitura (FR-050).
  - Um usuário perde o papel de Moderador com a tela da configuração aberta e tenta salvar: o salvamento é recusado, e a configuração continua como estava (FR-052).
  - Não há ação de cancelar ou desfazer para o shopper nesta feature.
- **Stability**: foco e texto digitado MUST NOT mudar por causa de status, marco ou indicador de digitação. O status muda no lugar, sem mexer na rolagem. Uma subtela aberta MUST NOT ser fechada por eventos do atendimento (FR-037, FR-038, FR-039).
- **Feedback & timing**:
  - Tag e marco de início: até 2 segundos (P95) depois da transferência (NFR-001).
  - Marco de fim e saída da tag: até 2 segundos (P95) depois do encerramento.
  - Lida: até 2 segundos (P95) depois que o Agente abre a conversa, com a confirmação de leitura ativada.
  - Mudança da configuração de confirmação de leitura: vale em até 2 segundos (P95) depois de o merchant salvar (NFR-005).
  - Indicador de digitação: aparece em até 2 segundos (P95) e some em até 10 segundos sem nova digitação (NFR-002).
  - Sem confirmação do Live Desk além desses tempos: nada novo aparece; o shopper vê o último estado confirmado (FR-045).
- **Forbidden behaviors (MUST NOT)**:
  - A tag "Atendimento humano" MUST NOT aparecer no modo IA, no teste do merchant ("Ao vivo") ou na pré-visualização.
  - Uma mensagem MUST NOT aparecer como Lida sem confirmação do Live Desk, com a confirmação de leitura desativada, nem voltar a um status anterior.
  - As mensagens que ficaram Entregue enquanto a confirmação de leitura estava desativada MUST NOT virar Lida quando a configuração é reativada.
  - O shopper MUST NOT ver o estado da confirmação de leitura nem aviso, texto ou ícone sobre ela.
  - A configuração de confirmação de leitura MUST NOT aparecer para Contribuidor, Visualizador, Atendimento humano e Marketing.
  - Mensagens do modo IA MUST NOT mostrar ✓ ou ✓✓.
  - Marcos MUST NOT ser juntados com avisos de carrinho.
  - A aceitação por um Agente e a transferência entre Agentes MUST NOT gerar marco.
  - O balão do Agente MUST NOT mostrar sobrenome, foto ou outro dado além do primeiro nome.
  - Os indicadores de "pensando" do agente de IA MUST NOT aparecer durante o atendimento humano.
  - Eventos do atendimento MUST NOT mudar foco, texto digitado, rolagem (no caso de status) ou fechar uma subtela.
  - O texto do campo de mensagem, a tela do modo de voz, o botão flutuante, a prévia e o contador MUST NOT mudar.
- **Reuse of existing components**:
  - *Tag do cabeçalho*: reaproveita a tag de modo do cabeçalho ("Ao vivo" / "Pré-visualização"), na mesma posição e na versão verde de "Ao vivo", com o texto "Atendimento humano". As duas nunca aparecem juntas.
  - *Marco de início*: reaproveita o aviso verde centralizado das mensagens ("{{produto}} adicionado ao carrinho"), com o texto e o horário do marco. Diferente do aviso de carrinho, nunca é juntado com outros avisos (FR-009).
  - *Marco de fim*: nova variante cinza do mesmo aviso centralizado, porque hoje o aviso só existe em verde, e o fim precisa se distinguir do início.
  - *Relógio (Enviando) e ícone vermelho de falha*: reaproveitam os ícones de hoje das mensagens do shopper.
  - *✓, ✓✓ cinza e ✓✓ azul*: novos, porque o widget não tem ícones de status de entrega ou leitura.
  - *Horário abaixo do balão*: novo, porque o widget não mostra horário hoje.
  - *Indicador de digitação*: reaproveita o balão de três pontos de hoje, com uma linha nova de texto abaixo ("Julia está digitando"), porque hoje o indicador não tem texto.
  - *Nome no topo do balão*: novo, porque hoje nenhuma mensagem mostra autor.
  - *Leitor de tela*: os anúncios seguem o padrão de acessibilidade das mensagens novas do widget.
  - *Configuração de confirmação de leitura no Live Desk*: nova, porque o Live Desk não tem hoje uma configuração para o status de leitura mostrado ao shopper, e o trio pediu que ela exista. O Engage define o componente, a posição e os textos, reaproveitando os padrões de configuração do próprio Live Desk (Clarifications, Q59). Esta spec não define a tela.
- **Content**: os textos abaixo são a base aprovada pelo PM em 2026-11-03. O designer pode ajustar a redação no protótipo final (etapa 3 do Golden Path), mantendo o significado e o VTEX Content Guide. Cada ajuste entra no Decision Log desta spec.

  | Elemento | pt | en | es |
  |---|---|---|---|
  | Tag do cabeçalho | Atendimento humano | Human support | Atención humana |
  | Marco de início | Encaminhado para atendente · 14:34 | Transferred to an agent · 2:34 PM | Transferido a un agente · 14:34 |
  | Marco de fim | Atendimento humano encerrado · 14:41 | Human support ended · 2:41 PM | Atención humana finalizada · 14:41 |
  | Digitação com nome | Julia está digitando | Julia is typing | Julia está escribiendo |
  | Digitação sem nome | Atendente está digitando | Agent is typing | Agente está escribiendo |
  | Rótulo de acessibilidade: Enviando | Enviando | Sending | Enviando |
  | Rótulo de acessibilidade: Enviada | Enviada às 14:32 | Sent at 2:32 PM | Enviado a las 14:32 |
  | Rótulo de acessibilidade: Entregue | Entregue · enviada às 14:32 | Delivered · sent at 2:32 PM | Entregado · enviado a las 14:32 |
  | Rótulo de acessibilidade: Lida | Lida · enviada às 14:32 | Read · sent at 2:32 PM | Leído · enviado a las 14:32 |

  Os textos da configuração de confirmação de leitura no Live Desk (nome, descrição e mensagens) são definidos pelo Engage, seguindo o VTEX Content Guide, e não fazem parte desta tabela.

- **Accessibility**:
  - Cada ícone de status tem rótulo para leitor de tela, com o status e o horário da mensagem, nunca o horário da leitura.
  - O leitor de tela anuncia o marco de início, o marco de fim e o indicador de digitação quando aparecem, sem mover o foco (NFR-004).
  - Ícones de status e marcos têm contraste mínimo de 3:1 com o fundo (NFR-003). As cores do protótipo (#adadad para cinza e #0366dd para azul) são referência; o cinza #adadad sobre branco tem contraste de cerca de 2,2:1, abaixo do mínimo, e as cores finais ficam com o design.
  - Lida e Entregue não se distinguem só pela cor para quem usa leitor de tela, porque os rótulos são diferentes.
- **Localization**: pt, en e es, os idiomas do widget. Horário em 24 horas em pt e es, em 12 horas em en, no fuso do dispositivo do shopper. Data em "dd/mm" em pt e es e "mm/dd" em en. O idioma segue o idioma do widget, como hoje. RTL: não se aplica, porque o widget não tem idiomas RTL.
- **Visual references**: `assets/01-inicio-atendimento-humano.png`, `assets/02-durante-atendimento-humano.png` e `assets/03-fim-atendimento-humano.png` (protótipo, 2026-11-03). Nos prints, o campo de mensagem mostra "Digite uma mensagem" e "Pergunte ao assistente"; pela FR-040, o texto do campo continua o configurado pelo merchant. As mensagens do agente de IA no print 1 aparecem sem horário; pela FR-010, elas mostram o horário.

## Privacy & Data Protection

| Data | Classification | Purpose and why it is necessary | Who sees or acts (by role), and how it is shown | Retention and end of life | Export, download, links | Shared with (incl. AI providers); leaves the country? | Data subject rights |
|---|---|---|---|---|---|---|---|
| Primeiro nome do Agente do Live Desk | Dado pessoal do Agente | O shopper saber quem está atendendo e perceber quando outra pessoa assume | Shopper da conversa: o primeiro nome, no topo das mensagens e no indicador de digitação. Sobrenome, foto e e-mail nunca são mostrados | Fica com cada mensagem no histórico da conversa, pelo mesmo tempo que o histórico | Nenhuma exportação, download ou link novo | Esta feature não cria compartilhamento novo. Transferência internacional: a mesma das mensagens da conversa hoje | Agente: mudar o nome no perfil muda só as mensagens novas; ao excluir os dados do Agente, as mensagens já enviadas mantêm o nome (decisão do PM em 2026-11-03) |
| Leitura das mensagens pelo Agente (se ele abriu a conversa) | Dado pessoal do Agente (atividade de trabalho) | O shopper saber que a mensagem foi vista, sem repetir nem desistir | Shopper da conversa: só o status Lida, e só com a confirmação de leitura ativada (FR-047). Com a configuração desativada, a leitura nunca chega ao shopper (FR-048). O horário da leitura não é mostrado, nem na tela nem no leitor de tela | Fica com cada mensagem no histórico, pelo mesmo tempo que ele | Nenhuma exportação, download ou link novo | Esta feature não cria compartilhamento novo | Não se aplica além do histórico da conversa |
| Indicação de que o Agente está digitando | Dado pessoal do Agente (atividade momentânea) | O shopper saber que uma resposta está vindo | Shopper da conversa, só enquanto acontece | Não fica no histórico | Não se aplica | Não é compartilhada | Não se aplica: não é guardada |
| Horários das mensagens e dos marcos | Dado pessoal do shopper e do Agente (quando cada um escreveu) | O shopper entender a sequência da conversa | Shopper da conversa: horário (e data, para outro dia) | Fica no histórico, pelo mesmo tempo que ele | Nenhuma exportação nova | Esta feature não cria compartilhamento novo | Os do histórico da conversa hoje |
| Mensagens do shopper e do Agente | Dado pessoal. Texto livre e mídia: podem conter dado pessoal sensível | Já existem hoje; a feature só muda como aparecem | Como hoje | Como hoje | Como hoje | Como hoje | Como hoje |
| Configuração de confirmação de leitura (ativada ou desativada) | Dado do projeto; não é dado pessoal | O merchant controlar se o shopper vê a leitura | Moderador e Suporte veem e alteram; os outros papéis não veem. O shopper não vê (FR-051, FR-052) | Fica com o projeto até o merchant mudar o valor | Nenhuma exportação, download ou link novo | Não é compartilhada | Não se aplica. Se o Live Desk registra quem alterou a configuração, isso segue as regras do Engage; esta spec não cria registro nem exibição de quem alterou |

- **Where personal data MUST NOT appear**: sobrenome, foto, e-mail ou outro dado do Agente no widget; o horário da leitura em qualquer lugar visível ao shopper; o nome do Agente no botão flutuante, na prévia de mensagem nova e no contador de não lidas; qualquer dado do Agente em URLs; o estado da configuração de confirmação de leitura em qualquer lugar visível ao shopper.

## Edge Cases

- **Data**:
  - Agente sem nome configurado: mensagens sem nome; indicador "Atendente está digitando" (FR-027, FR-031).
  - Nome muito longo: o nome fica numa linha só, cortado com reticências quando não cabe na largura do balão (FR-025).
  - Mensagens de antes do lançamento no histórico: continuam sem horário, nome ou status (FR-010).
  - Nome mudado no meio do atendimento: as mensagens antigas mantêm o nome antigo; as novas mostram o novo (FR-028).
  - Muitas mensagens no mesmo minuto: só a última do grupo mostra horário e status (FR-014).
  - Mensagens de outro dia no histórico: data e hora (FR-013).
  - Mensagem do Agente com mídia, produto ou lista: o nome aparece no topo, e o horário abaixo, como numa mensagem de texto (FR-010, FR-025).
- **State & lifecycle**:
  - Atendimento encerrado na fila, sem Agente: o mesmo encerramento (FR-006).
  - Mensagem enviada no momento do encerramento: vale a ordem em relação ao marco de fim (FR-024).
  - Mensagem Entregue no encerramento: continua Entregue (FR-021).
  - Status repetido ou fora de ordem: o status só avança (FR-020).
  - Falha de envio no atendimento: ícone vermelho de hoje (FR-023).
  - Atendimento já aberto no lançamento: tag e status das novas, sem marco de início retroativo (FR-046).
  - Vários atendimentos na mesma conversa: marcos próprios, em ordem (FR-008).
  - Confirmação de leitura desativada: as mensagens ficam Entregue, mesmo com o Agente com a conversa aberta (FR-048).
  - Configuração desativada com um atendimento aberto e mensagens já Lida: continuam Lida; as seguintes ficam Entregue (FR-050).
  - Configuração reativada: as mensagens que ficaram Entregue no período desativado continuam Entregue; só as recebidas depois seguem a regra de leitura (FR-050).
  - Atendimento já aberto no lançamento: a configuração já vale ativada, sem ação do merchant (FR-047, FR-046).
- **Multiple instances & navigation**:
  - Duas abas: só uma fica ativa, como hoje; "Usar aqui" traz o estado atual (FR-034).
  - Recarregar e reabrir o chat: tudo volta igual (FR-034).
  - Subtelas: a tag continua; eventos aparecem ao voltar, em ordem; o fim tira a tag na hora (FR-002, FR-037).
  - Chat fechado: botão flutuante, prévia e contador como hoje (FR-036).
  - Configuração mudada com o shopper offline, em outra aba, numa subtela ou com o chat fechado: ao voltar, os status aparecem no estado real; o que já era Lida continua Lida (FR-035, FR-037, FR-050).
  - Outro dispositivo: nada é lembrado, como hoje.
  - Voltar e avançar no navegador, links diretos: não se aplicam, porque o widget não tem rotas próprias.
  - Sessão do shopper expirada: não acontece durante o atendimento humano, porque a sessão não expira por inatividade enquanto há atendimento aberto (catálogo de papéis, seção 5).
- **User & permissions**:
  - Não há papéis para o shopper; ele vê só a própria conversa.
  - Agente do Live Desk com papel alterado durante o atendimento: o shopper continua vendo os eventos do atendimento, sem mudança (Roles & Permissions).
  - Isolamento entre projetos e lojas: cada conversa pertence a um canal de Shopping Assistant; nada de uma conversa aparece em outra.
  - Teste do merchant e pré-visualização: sem atendimento humano, sem tag (FR-004).
  - Contribuidor, Visualizador, Atendimento humano e Marketing: a configuração de confirmação de leitura fica oculta (FR-052).
  - Moderador ou Suporte: veem e alteram a configuração (FR-052).
  - Papel mudado durante a sessão, com a tela da configuração aberta: o salvamento é recusado com a mensagem padrão de permissão do Live Desk, e a configuração continua como estava (FR-052).
  - Quotas e limites: não se aplicam, porque a feature não cria ações com limite.
- **Concurrency between users**:
  - Dois Agentes na mesma conversa (transferência): cada mensagem mostra o nome de quem a enviou; mensagens de Agentes diferentes são autores diferentes no agrupamento (FR-014, FR-026).
  - Um Agente abre a conversa enquanto o shopper manda mensagens: as que chegam com a conversa aberta viram Lida assim que chegam, com a confirmação de leitura ativada (FR-019).
  - Dois Moderadores salvam valores diferentes da configuração ao mesmo tempo: vale o último valor salvo, e o outro vê o valor atualizado na próxima vez que abre a tela, sem aviso de conflito (FR-052).
- **Privacy & data**:
  - Dados do Agente excluídos a pedido: as mensagens já enviadas mantêm o nome (FR-028).
  - Horário da leitura: nunca aparece para o shopper (Privacy & Data Protection).
  - Confirmação de leitura desativada: a leitura do Agente nunca chega ao shopper (FR-048).
  - Prévia do chat fechado: sem nome do Agente (FR-036).
- **Integration**:
  - Live Desk indisponível ou sem informar um evento: último status confirmado, sem indicador de digitação, tag até o fim confirmado, sem mensagem de erro nova (FR-045).
  - Falha ao salvar a configuração de confirmação de leitura: a configuração continua como estava, e o erro segue o padrão do Live Desk (FR-052).
  - Conexão do shopper cai: Enviando até reconectar; ao reconectar, o estado real aparece (FR-035).
  - O agente de IA atrasa a mensagem de transferência: a tag e o marco seguem o momento da transferência, não a mensagem do agente de IA.
- **Scale & performance**:
  - Muitas mensagens do shopper na fila: todas viram Lida juntas quando o Agente abre a conversa, em até 2 segundos, com a confirmação de leitura ativada (FR-019, NFR-001).
  - Projeto com muitos atendimentos abertos quando a configuração muda: a mudança vale para todos eles em até 2 segundos (P95) depois do salvamento (NFR-005).
  - Histórico longo: horários, nomes, status e marcos voltam para todas as mensagens que o histórico já carrega hoje.
- **i18n & accessibility**:
  - Idioma en: 12 horas; pt e es: 24 horas (FR-012).
  - Fuso do dispositivo diferente do fuso da loja: vale o do dispositivo (FR-012).
  - Leitor de tela: rótulos de status com o horário da mensagem; anúncio de marcos e do indicador de digitação sem mover o foco (NFR-004).
  - Contraste: mínimo de 3:1 para ícones de status e marcos (NFR-003).
  - Textos da configuração de confirmação de leitura: nos idiomas do Live Desk, definidos pelo Engage (FR-053).
  - RTL: não se aplica.

## Inputs for Architecture & Engineering

- **Affected product surfaces and modules**: Shopping Assistant (cabeçalho, lista de mensagens, indicador de digitação, histórico da conversa); o caminho das mensagens e dos eventos entre o Live Desk e o Shopping Assistant; a tela de configurações do Live Desk, só para a configuração de confirmação de leitura.
- **Teams and products involved**:
  - Experience: Shopping Assistant e o canal de mensagens até ele.
  - Engage: o Live Desk precisa informar ao Shopping Assistant a transferência (inclusive para a fila), o encerramento (inclusive na fila), a leitura pelo Agente, a digitação do Agente e o primeiro nome do Agente em cada mensagem. O Engage também entrega a configuração de confirmação de leitura (por projeto, ativada por padrão, alterada só por Moderador e Suporte e oculta para os outros papéis) e deixa de informar a leitura ao Shopping Assistant enquanto ela está desativada (FR-047 a FR-053). A tela do Live Desk não muda além dessa configuração, cujo nome, posição e textos o Engage define; o Engage é informado de que, com a configuração ativada, abrir a conversa faz o shopper ver as mensagens como Lida.
  - Engine: processamento das mensagens e do ciclo do atendimento entre o Live Desk e o canal.
  - Nexus: a mensagem do agente de IA que anuncia a transferência continua como hoje.
  - Design: redação final e cores finais no protótipo da etapa 3.
- **Data and persistence expectations**:
  - Por atendimento humano: horário de início e de fim, em ordem, na conversa (FR-005, FR-006, FR-008).
  - Por mensagem: horário (FR-010); autor (shopper, agente de IA ou um Agente específico) (FR-014); primeiro nome do Agente no momento do envio (FR-025, FR-028); status das mensagens do shopper no atendimento (FR-018, FR-021).
  - Tudo isso fica pelo mesmo tempo que o histórico da conversa e volta igual ao recarregar, reabrir o chat e usar "Usar aqui" (FR-034). Não segue para outro dispositivo, como hoje.
  - A digitação do Agente não é guardada.
  - Por projeto: o valor da confirmação de leitura (ativada por padrão), que vale para todas as conversas do Shopping Assistant do projeto e fica até o merchant mudar (FR-047, FR-049, FR-050).
- **Interactions with other modules or products**:
  - Live Desk (Engage): fonte da transferência, do encerramento, da leitura, da digitação e do nome, e dono da configuração de confirmação de leitura. Indisponível: FR-045. Falha ao salvar a configuração: FR-052.
  - Agente de IA (Nexus): continua anunciando a transferência; durante o atendimento, seus indicadores de "pensando" não aparecem (FR-033).
  - WhatsApp: sem mudança (FR-043).
- **Volume and scale**: um evento de status por mensagem do shopper no atendimento humano, um evento por abertura de conversa pelo Agente (que pode marcar várias mensagens como Lida de uma vez) e eventos de digitação enquanto o Agente digita. Uma mudança da configuração de confirmação de leitura vale para todas as conversas abertas do projeto de uma vez. Os picos seguem os picos de atendimento humano do Live Desk no Shopping Assistant.
- **Perceived performance and availability**: NFR-001 (2 segundos, P95, para tag, marcos, Lida e início da digitação); NFR-002 (10 segundos para o indicador sumir); NFR-005 (2 segundos, P95, para a mudança da configuração valer); FR-045 (falha do Live Desk sem erro para o shopper).
- **Privacy and security impact**: o shopper passa a ver o primeiro nome do Agente e, com a confirmação de leitura ativada, se ele leu as mensagens. O merchant pode desativar a leitura. O horário da leitura não é mostrado. Só Moderador e Suporte veem e alteram a configuração. O nome fica com as mensagens mesmo depois da exclusão dos dados do Agente (decisão do PM). Ver Privacy & Data Protection.
- **Measurement needs**:
  - SC-001: para cada atendimento humano da amostra de QA, os horários de transferência e de encerramento registrados no Live Desk, e o que o widget mostrou (tag, marcos e horários).
  - Tempos de NFR-001: tempo entre cada evento no Live Desk e a mudança no widget.
  - SC-002: para cada conversa da amostra de QA, o estado da configuração de confirmação de leitura do projeto e o status que o widget mostrou para as mensagens do shopper (se alguma aparece como Lida).
  - Tempo de NFR-005: tempo entre o salvamento da configuração e o efeito nas conversas abertas.
- **Expansion conversation catalog entry**: Not applicable: the feature does not create or change a way to start a conversation. Ela muda só como o atendimento humano aparece dentro de uma conversa já aberta e uma configuração do Live Desk sobre a leitura, e não cria nem muda um canal, um gatilho, uma automação nem uma janela de atribuição.
- **Rollout and compatibility**:
  - Primeiro em projetos de teste da VTEX; depois para todos os canais de Shopping Assistant de uma vez, sem ação do merchant.
  - A entrega só sai quando o Live Desk informa transferência, encerramento, leitura, digitação e primeiro nome do Agente e quando a configuração de confirmação de leitura está disponível no Live Desk (BD-006). No lançamento, a configuração vem ativada em todos os projetos, inclusive nos que já têm atendimento aberto (FR-047).
  - Atendimentos abertos no lançamento: FR-046.
  - Mensagens antigas no histórico, de antes do lançamento: continuam como hoje, sem horário, nome ou status (FR-010).
  - O que continua igual: WhatsApp, Live Desk (exceto a configuração de confirmação de leitura), texto do campo de mensagem, mensagem do agente de IA, modo de voz, botão flutuante, prévia, contador, teste do merchant e pré-visualização.
- **Technical hypotheses (non-binding)**, observadas no produto em 2026-11-03, para a arquitetura e a engenharia validarem:
  - Hoje o canal entre a plataforma e o widget não envia ao widget nenhum evento de início ou fim de atendimento, de entrega ou leitura, nem o nome de quem mandou a mensagem; o único sinal ligado ao atendimento é o que impede a sessão de expirar.
  - Hoje o indicador de digitação recebido pelo widget não diz quem está digitando.
  - Hoje o histórico guardado não tem autor nem limites de atendimento, então mensagens do agente de IA e do Agente não se distinguem.
  - O widget já tem uma opção de mostrar a data das mensagens e um formatador de horário, nenhum dos dois usado.
  - O aviso verde centralizado junta avisos seguidos num texto fixo de carrinho; isso precisa mudar para os marcos (FR-009).
  - Hipótese do trio (comentário do Kallil Souza dos Santos, 2026-11-24): ao desativar a configuração de confirmação de leitura no Live Desk, o `chats-engine` deixa de repassar o status de leitura (`msg.read`).

## Binding Decisions

- **BD-001**: Só o Shopping Assistant muda; o WhatsApp e a tela do Live Desk continuam como hoje, exceto a configuração de confirmação de leitura (BD-009). — Rationale: escopo do PM; o WhatsApp já tem horário e status próprios do app.
- **BD-002**: O status de leitura só existe nas mensagens do shopper enviadas durante o atendimento humano, nunca no modo IA, e Lida só aparece com a confirmação do Live Desk e com a confirmação de leitura ativada (BD-009). — Rationale: no modo IA não há pessoa para ler; mostrar leitura sem confirmação engana o shopper; e o merchant pode escolher não mostrá-la.
- **BD-003**: O shopper vê só o primeiro nome do Agente do Live Desk; nunca sobrenome, foto, e-mail ou o horário da leitura. — Rationale: minimização de dados pessoais do Agente.
- **BD-004**: Toda mensagem em balão ou cartão enviada a partir do lançamento mostra o horário, em qualquer modo, inclusive no teste do merchant e na pré-visualização, com o formato por idioma da FR-012 e da FR-013. — Rationale: decisão do PM para toda conversa, não só para o atendimento humano.
- **BD-005**: Não há configuração obrigatória para o merchant; o comportamento vale para todos os canais de Shopping Assistant. A única configuração é a confirmação de leitura no Live Desk (BD-009), opcional. — Rationale: o PM quer a mesma experiência para todos os shoppers, e o trio quer que o merchant possa esconder a leitura sem precisar ativar nada para a feature funcionar.
- **BD-006**: A entrega só sai com todos os elementos: tag, marcos, horário, status com Lida, nome do Agente, indicador de digitação com nome e a configuração de confirmação de leitura disponível no Live Desk. — Rationale: os elementos só fazem sentido juntos para o shopper; uma entrega parcial deixaria o atendimento humano pela metade; e o merchant precisa do controle da leitura desde o primeiro dia.
- **BD-007**: Marcos, nomes, status e horários ficam no histórico da conversa pelo mesmo tempo que ele e voltam iguais ao recarregar. — Rationale: o shopper precisa encontrar a conversa como a deixou.
- **BD-008**: O texto do campo de mensagem, a mensagem do agente de IA que anuncia a transferência, a tela do modo de voz, o botão flutuante, a prévia e o contador não mudam. — Rationale: escopo do PM; a feature complementa o que existe.
- **BD-009**: O merchant controla a confirmação de leitura no Live Desk: uma configuração por projeto, ativada por padrão para todos os projetos no lançamento, que só o Moderador e o Suporte veem e alteram. Desativada, as mensagens do shopper chegam até Entregue e nunca aparecem como Lida; a mudança vale na hora, o que já era Lida continua Lida, e na reativação as mensagens que ficaram Entregue continuam Entregue. O shopper não vê o estado da configuração nem explicação, e o WhatsApp não muda. — Rationale: o merchant pode querer evitar a impressão de atendimento lento, porque o shopper pode ler "Lida" sem resposta como ter sido ignorado, enquanto o Agente procura uma informação ou atende em paralelo (comentário do trio, 2026-11-24).

## Success Criteria

- **SC-001**: Em 100% dos atendimentos humanos de uma amostra de QA, a tag, os marcos de início e de fim e os horários mostrados ao shopper batem com o que aconteceu no Live Desk. — Measured by: amostra de QA em projetos de teste e, depois do lançamento, em atendimentos reais, comparando os horários de transferência e encerramento do Live Desk com o que o widget mostrou. — Validates: FR-001 a FR-013, FR-034, NFR-001.
- **SC-002**: Em 100% das conversas de uma amostra de QA com a confirmação de leitura desativada, nenhuma mensagem do shopper aparece como Lida, e todas ficam Entregue ou no último status alcançado antes da desativação. Com a configuração ativada, vale o comportamento da FR-019. — Measured by: amostra de QA em projetos de teste e, depois do lançamento, em atendimentos reais, alternando a configuração e comparando o estado dela com o status que o widget mostrou. — Validates: FR-047 a FR-051, NFR-005.

## Premises & Dependencies

- **Premise**: o comportamento atual descrito em Overview & Problem Statement. — Source: observado no produto em 2026-11-03.
- **Premise**: as regras de horário, status, agrupamento e acessibilidade da mensagem da Natali, com os ajustes das Clarifications (Q2, Q3, Q13, Q27, Q28). — Source: mensagem no Slack de 2026-11-03, confirmada pelo PM em 2026-11-03.
- **Premise**: no teste do merchant no onboarding ("Ao vivo") e na pré-visualização não há atendimento humano, então a tag "Atendimento humano" nunca aparece junto delas. — Source: confirmado pelo PM em 2026-11-03.
- **Premise**: o Agente do Live Desk pode ter um nome configurado no perfil da plataforma. — Source: informado pelo PM em 2026-11-03.
- **Premise**: a conversa do Shopping Assistant segue a sessão do navegador; só uma aba fica ativa por vez; a sessão não expira por inatividade enquanto há atendimento humano aberto. — Source: catálogo de papéis, seção 5, e observado no produto em 2026-11-03.
- **Premise**: o widget tem os idiomas pt, en e es. — Source: observado no produto em 2026-11-03.
- **Premise**: as decisões de escopo, privacidade, usabilidade, critério de sucesso e rollout desta spec. — Source: confirmadas pelo PM em 2026-11-03 (ver Clarifications).
- **Premise**: o merchant pode ter motivo para esconder a leitura do shopper (o shopper pode ler "Lida" sem resposta como ter sido ignorado), e o trio decidiu que isso vira uma configuração no Live Desk, ativada por padrão para todos. — Source: comentário do Kallil Souza dos Santos (trio), encaminhado pelo Paulo Bernardo em 2026-11-24, e decisões do PM em 2026-11-24 (Clarifications, Q52 a Q65).
- **Dependency**: squad Engage, para o Live Desk informar transferência (inclusive para a fila), encerramento (inclusive na fila), leitura, digitação e primeiro nome do Agente, e para entregar a configuração de confirmação de leitura (tela, permissões e comportamento), deixando de informar a leitura quando ela está desativada. A entrega só sai com isso (BD-006).
- **Dependency**: squad Engine, para o processamento das mensagens e do ciclo do atendimento entre o Live Desk e o canal.
- **Dependency**: squad Nexus, informado de que a mensagem de transferência do agente de IA continua e de que seus indicadores de "pensando" não aparecem durante o atendimento humano.
- **Dependency**: design, para a redação final e as cores finais no protótipo da etapa 3, dentro das regras de Content e Accessibility.

## Decisions to Validate in the FDD

None.

## Decision Log

- **2026-11-24** — Decision: o merchant ganha uma configuração de confirmação de leitura no Live Desk, uma por projeto, ativada por padrão para todos os projetos no lançamento (inclusive os com atendimento aberto), que só o Moderador e o Suporte veem e alteram (oculta para Contribuidor, Visualizador, Atendimento humano e Marketing). Desativada, as mensagens do shopper seguem Enviando, Enviada e Entregue e nunca aparecem como Lida, e o WhatsApp não muda. A mudança vale na hora (até 2 segundos, P95): o que já era Lida continua Lida, e na reativação as mensagens que ficaram Entregue continuam Entregue. Nada mais muda, e o shopper não vê o estado da configuração nem explicação. Salvamento de quem perdeu o papel é recusado com a mensagem padrão de permissão do Live Desk, e com dois Moderadores vale o último salvamento. A tela (nome, posição e textos) é do Engage, e a entrega só sai com a configuração disponível (estende a BD-006). Nenhum item vai para Decisions to Validate in the FDD. Revisa as respostas da Q9 (o merchant não ganha configuração nova) e da Q43 (nada muda na tela do Live Desk), e qualifica a Q21 (a regra de virar Lida vale com a configuração ativada). — Why: o merchant pode querer evitar a impressão de atendimento lento, porque o shopper pode ler "Lida" sem resposta como ter sido ignorado, enquanto o Agente procura uma informação, valida um dado ou atende em paralelo. — Source: comentário do Kallil Souza dos Santos (trio), encaminhado pelo Paulo Bernardo em 2026-11-24 ([link](https://vtex.slack.com/archives/D080GMYDY3B/p1795553602648089)); PM, Matheus Soares, 2026-11-24 (Q52 a Q65). — Affects: Fontes, Termos, Overview & Problem Statement (Problema, Por que agora), Jobs-to-be-Done, Scope (In scope, Out of scope), Roles & Permissions (matriz, tabela da configuração, Unauthorized experience, role changes, Concurrency between users), Journey 2 (passos 4, 5, 8 e 9, Independent Test, cenários 2, 3 e 11 a 19), FR-019, FR-020, FR-043, FR-044, FR-047 a FR-053, NFR-005, Key Entities, Design & Usability Vision (Entry points, End-to-end flow, States, Defaults, Multiple instances, Interruptions, Feedback & timing, Forbidden behaviors, Reuse, Content), Privacy & Data Protection, Edge Cases, Inputs for Architecture & Engineering, BD-001, BD-002, BD-005, BD-006, BD-009, SC-002, Premises & Dependencies, Clarifications (Q52 a Q65).
- **2026-11-24** — Decision: Inputs for Architecture & Engineering ganha o item "Expansion conversation catalog entry" como "Not applicable", porque a feature não cria nem muda uma forma de iniciar conversa. — Why: o item passou a ser obrigatório em todas as specs na emenda de 2026-11-12 da constituição, e esta spec foi escrita antes dele. — Source: regra do repositório para qualquer emenda de spec escrita antes dessa data (Princípio XII da constituição). — Affects: Inputs for Architecture & Engineering.

## Clarifications

### Session 2026-11-03

- Q1: Esta spec cobre uma única entrega com todos os elementos? → A: Sim, uma entrega só, com tag, marcos, horário, status de leitura, nome do Agente e indicador de digitação com nome.
- Q2: O estado de falha "Não enviada · Tentar de novo" entra nesta spec? → A: Não. A falha continua como hoje: ícone vermelho, sem ação.
- Q3: No modo IA, o que acontece com o relógio e o ícone de falha das mensagens do shopper? → A: Ficam como hoje, com o horário e sem ticks.
- Q4: O WhatsApp fica fora desta spec? → A: Sim. Só o Shopping Assistant muda.
- Q5: Quais layouts e modos entram no escopo? → A: Janela flutuante, tela cheia, mobile e embutido. A tela do modo de voz continua como hoje, e os elementos aparecem nas mensagens quando o shopper volta para o texto.
- Q6: O que aparece quando o cabeçalho já mostra "Ao vivo" e um atendimento humano começa? → A: Isso não acontece. "Ao vivo" é só o teste no onboarding, e nesse estado não há atendimento humano.
- Q7: O texto do campo de mensagem muda? → A: Não. Continua o configurado pelo merchant nos dois modos.
- Q8: A mensagem do agente de IA que anuncia a transferência muda? → A: Não. Continua como hoje, governada pelo Nexus.
- Q9: O merchant ganha alguma configuração nova? → A: Não. Vale para todos os canais. Revisada em 2026-11-24: ganha a configuração de confirmação de leitura no Live Desk (Q52 a Q65 e Decision Log).
- Q10: Qual nome do Agente aparece? → A: Só o primeiro nome do perfil do Agente na plataforma.
- Q11: O que o shopper vê quando o Agente não tem nome configurado? → A: Mensagens sem nome; indicador "Atendente está digitando".
- Q12: Se o Agente muda o nome, o que acontece com as mensagens antigas? → A: Cada mensagem mantém o nome do momento do envio.
- Q13: O rótulo de acessibilidade do status usa o horário da mensagem ou o da leitura? → A: O horário da mensagem, igual ao da tela ("Lida · enviada às 14:32").
- Q14: Marcos, nome e status ficam no histórico? → A: Sim, pelo mesmo tempo que o histórico, e voltam ao recarregar.
- Q15: A foto do Agente aparece? → A: Não. Só o nome.
- Q16: Quando aparecem a tag e o marco de início? → A: Na transferência, inclusive enquanto a conversa espera na fila.
- Q17: Aparece marco quando um Agente aceita a conversa? → A: Não.
- Q18: O que o shopper vê na transferência entre Agentes ou filas? → A: Nenhum marco novo; as próximas mensagens mostram o novo nome.
- Q19: O que o shopper vê se o atendimento é encerrado na fila, sem Agente? → A: O mesmo encerramento: a tag some e aparece o marco cinza com o horário.
- Q20: Qual o significado de cada status? → A: Enviando até a plataforma receber; Enviada quando a plataforma recebeu; Entregue quando chegou ao atendimento humano, inclusive na fila; Lida quando um Agente abriu a conversa com a mensagem.
- Q21: Como as mensagens viram Lida? → A: Ao abrir a conversa, todas as Entregue viram Lida juntas; com a conversa aberta, cada nova vira Lida ao chegar; fora disso, ficam Entregue até o Agente abrir de novo. Qualificada em 2026-11-24: vale com a confirmação de leitura ativada; desativada, ficam Entregue (Q54).
- Q22: Quais mensagens do shopper têm status? → A: Só as enviadas entre o marco de início e o de fim.
- Q23: O que acontece com o status depois do encerramento? → A: Cada mensagem mantém o último status alcançado.
- Q24: Quando o indicador de digitação aparece e some? → A: Aparece enquanto o Agente digita; some quando a mensagem chega ou em até 10 segundos depois que ele para. Durante o atendimento humano, os indicadores de "pensando" do agente de IA não aparecem.
- Q25: O nome do Agente aparece em todas as mensagens? → A: Só na primeira de cada sequência seguida do mesmo Agente.
- Q26: Os textos propostos estão aprovados? → A: São a base. A spec não precisa fechar a redação final agora; o designer pode revisar no protótipo final antes de passar para engenharia.
- Q27: Em que formato aparece o horário? → A: 24 horas em pt e es; 12 horas em en ("2:32 PM"). Fuso do dispositivo do shopper.
- Q28: Mensagens de outro dia mostram só o horário? → A: Não. Outro dia mostra data e hora: "02/11 · 14:32" em pt e es, "11/02 · 2:32 PM" em en.
- Q29: Como funciona o agrupamento por autor e minuto? → A: Mensagens seguidas do mesmo autor no mesmo minuto mostram horário e status só na última. Shopper, agente de IA e cada Agente são autores diferentes. Vale também no modo IA.
- Q30: Quais mensagens têm horário? → A: Todas em balão ou cartão (texto, mídia, produtos, listas e botões), de todos os autores. Respostas que aparecem aos poucos ganham o horário ao terminar. Avisos de carrinho não têm horário.
- Q31: Marcos podem ser juntados com avisos de carrinho? → A: Nunca.
- Q32: O que muda no chat fechado? → A: Nada no botão flutuante, na prévia e no contador. Ao abrir, tudo já está no lugar.
- Q33: Status, marcos e indicador podem mexer em rolagem, foco ou texto digitado? → A: Nunca no foco ou no texto. Status muda no lugar, sem mexer na rolagem. Marcos e indicador seguem a regra de rolagem das mensagens novas de hoje.
- Q34: O que acontece quando o shopper perde a conexão? → A: A mensagem fica Enviando até reconectar; ao reconectar, tudo se atualiza para o estado real, inclusive o marco de fim com o horário em que o atendimento terminou.
- Q35: Uma mensagem enviada no momento do encerramento tem status? → A: Vale a ordem no chat em relação ao marco de fim.
- Q36: Vários atendimentos na mesma conversa têm marcos próprios? → A: Sim, cada um com os seus, em ordem.
- Q37: Quais critérios de sucesso? → A: Em 100% dos atendimentos de uma amostra de QA, tag, marcos e horários batem com o Live Desk.
- Q38: Qual o tempo máximo para cada mudança aparecer? → A: Até 2 segundos (P95).
- Q39: Quais regras de acessibilidade valem? → A: O leitor de tela anuncia marcos e indicador de digitação sem mover o foco; rótulos "Enviando", "Enviada às 14:32", "Entregue · enviada às 14:32" e "Lida · enviada às 14:32"; cores finais com o design, com contraste mínimo de 3:1.
- Q40: Como deve ser o lançamento? → A: Primeiro em projetos de teste da VTEX, depois para todos os canais de uma vez. Atendimentos já abertos mostram a tag e o status das mensagens novas, sem marco de início retroativo.
- Q41: E se o Live Desk ainda não informar leitura, digitação ou nome? → A: A entrega só sai com tudo. (A validação no FDD foi retirada na Q46.)
- Q42: O que o shopper vê se o Live Desk fica indisponível? → A: Último status confirmado, nunca Lida sem confirmação; sem indicador de digitação; tag até o fim ser confirmado; nenhuma mensagem de erro nova.
- Q43: Algo muda na tela do Live Desk? → A: Não. O Engage é informado de que abrir a conversa faz o shopper ver Lida. Revisada em 2026-11-24: a tela ganha só a configuração de confirmação de leitura, e Lida vale com ela ativada (Q52 a Q65 e Decision Log).
- Q44: Se os dados do Agente são excluídos, o que acontece com o nome nas mensagens já enviadas? → A: As mensagens já enviadas mantêm o nome.
- Q45: Quais decisões vão para validação no FDD? → A: Nenhuma. O trio decide tudo.
- Q46: Como fica a dependência do Live Desk, dado o conflito entre a Q41 e a Q45? → A: Sem decisão no FDD. A dependência fica registrada em Premises & Dependencies e nas Inputs for Architecture & Engineering, e a entrega só sai com tudo.
- Q47: A tag continua nas subtelas do chat? → A: Sim, em todas as telas do chat.
- Q48: O que acontece com eventos enquanto o shopper está numa subtela? → A: Nada interrompe a subtela. Ao voltar, tudo aparece atualizado, em ordem. Se o atendimento terminou, a tag some na hora.
- Q49: O que acontece com um primeiro nome muito longo para o balão? → A: Fica numa linha só, cortado com reticências.
- Q50: O teste do merchant e a pré-visualização mostram o horário? → A: Sim. Fora isso, continuam como hoje.
- Q51: Mensagens de antes do lançamento ganham horário? → A: Não. Só as mensagens enviadas a partir do lançamento mostram horário; as antigas continuam como hoje.

### Session 2026-11-24

Emenda pedida pelo comentário do Kallil Souza dos Santos (trio), encaminhado pelo Paulo Bernardo: uma configuração no Live Desk para desativar a confirmação de leitura, ativada por padrão para todos.

- Q52: A configuração do Live Desk que desativa a confirmação de leitura vale para quais canais nesta spec? → A: Só o Shopping Assistant; o WhatsApp continua como hoje.
- Q53: Em que nível a configuração vale? → A: Uma configuração por projeto, valendo para todas as conversas do Shopping Assistant do projeto.
- Q54: Com a configuração desativada, o que o shopper vê no status das mensagens durante o atendimento humano? → A: Continua vendo Enviando, Enviada e Entregue, com horário; nunca vê Lida (✓✓ cinza é o último status).
- Q55: Quando o merchant muda a configuração com atendimentos humanos já abertos, o que acontece? → A: Vale na hora para todos os atendimentos abertos: mensagens já Lida continuam Lida (nunca voltam), e as seguintes seguem a nova configuração.
- Q56: Se o merchant reativar a configuração com um atendimento aberto, o que acontece com as mensagens que ficaram Entregue enquanto ela estava desativada? → A: Continuam Entregue para sempre; só as mensagens recebidas depois da reativação seguem a regra de leitura (FR-019).
- Q57: Com a configuração desativada, algum outro elemento da spec muda, e o shopper recebe alguma explicação de que a leitura está desligada? → A: Nada mais muda e o shopper não vê nenhuma explicação; só o status Lida deixa de existir.
- Q58: Quais papéis podem ligar e desligar a configuração no Live Desk? → A: Só o Moderador do projeto (e o Suporte interno da VTEX); Contribuidor, Visualizador, Atendimento humano e Marketing não têm acesso.
- Q59: Quem define a tela da configuração no Live Desk (nome, descrição, posição e textos)? → A: Esta spec define só o comportamento de produto (padrão ativado, o que controla, quem altera, efeito no shopper) e registra a tela como dependência do Engage, que define nome, posição e textos.
- Q60: A configuração precisa estar disponível no lançamento da feature? → A: Sim. A entrega só sai com a configuração disponível no Live Desk (estende a BD-006), ativada por padrão para todos os projetos, inclusive os que já têm atendimento aberto.
- Q61: Em quanto tempo a mudança da configuração deve valer para as conversas (P95)? → A: Até 2 segundos depois de o merchant salvar, igual à NFR-001 (NFR-005).
- Q62: Qual critério de sucesso novo mede a configuração, e ela vai para Decisions to Validate in the FDD? → A: SC-002 (em 100% das conversas de uma amostra de QA com a configuração desativada, nenhuma mensagem aparece como Lida). Não vai para o FDD: é decisão do trio, e só a dependência do Engage fica registrada.
- Q63: O que um papel sem acesso (Contribuidor, Visualizador, Atendimento humano, Marketing) vê no Live Desk em relação à configuração? → A: A configuração fica oculta; esses papéis não sabem que ela existe.
- Q64: Se o papel de um usuário muda enquanto ele está com a tela aberta, o que acontece quando ele tenta salvar? → A: O salvamento é recusado com a mensagem padrão de permissão do Live Desk, e a configuração continua como estava; a tela deixa de mostrar o controle na próxima vez que é aberta.
- Q65: Se dois Moderadores salvam valores diferentes ao mesmo tempo, o que vale? → A: Vale o último valor salvo; o outro Moderador vê o valor atualizado na próxima vez que abre a tela, sem aviso de conflito.
