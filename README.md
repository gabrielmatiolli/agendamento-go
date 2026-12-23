# Agendamento em tempo real

Agenda online para estúdios e clínicas, feita em Go, PostgreSQL e React. O cliente reserva pelo celular sem criar conta, e duas pessoas nunca ficam com o mesmo horário.

**[Ver o site no ar](https://agendamento-go-production.up.railway.app)** · [Agenda do estúdio](https://agendamento-go-production.up.railway.app/estudio), no botão "Ver como estúdio"

![Um fio de prumo amarelo para às dez horas na régua de um dia de agendamentos](web/public/og.png)

O Estúdio Prumo, os profissionais e os clientes da demonstração são fictícios.

## Como rodar

Você precisa de Go 1.27, Node 24 e Docker.

1. Copie `.env.example` para `.env`.
2. Suba o banco: `docker compose up -d --wait`
3. Compile as telas, dentro de `web`: `npm ci` e depois `npm run build`
4. Na raiz, inicie o servidor: `go run ./cmd/server`

A reserva fica em http://localhost:8090 e a área do estúdio em http://localhost:8090/estudio. A senha local está no `.env`.

Para editar as telas com atualização automática, deixe o servidor rodando e use `npm run dev` em `web`.

## Como funciona

```mermaid
flowchart LR
  A[Navegador] -->|reserva| B[API em Go]
  B -->|transação| C[(PostgreSQL)]
  C -->|NOTIFY após o commit| B
  B -->|Server-Sent Events| A
```

| Pasta | Conteúdo |
|---|---|
| `cmd/server` | Inicialização, configuração e encerramento |
| `internal/agenda` | Regras de horário, sem banco nem HTTP |
| `internal/store` | SQL, transações e avisos do PostgreSQL |
| `internal/api` | Rotas, login e eventos ao vivo |
| `web` | React, embutido no executável por `go:embed` |

## Decisões técnicas

**O banco garante que não há horário duplicado.** Uma restrição `EXCLUDE` recusa períodos sobrepostos para o mesmo profissional. Consultar antes de gravar não bastaria: duas requisições poderiam ver o horário livre ao mesmo tempo. Reservas e bloqueios usam a mesma tabela, então a regra vale entre eles.

**Uma trava por profissional organiza a fila.** Só com a restrição, 60 reservas simultâneas geraram deadlocks no teste: uma foi gravada e as outras 59 receberam erro 500. Com `FOR NO KEY UPDATE` na linha do profissional, as 59 recebem a resposta correta, 409.

**`LISTEN/NOTIFY` em vez de aviso em memória.** O aviso só sai se a transação for confirmada e chega a todas as instâncias do servidor.

**Server-Sent Events em vez de WebSocket.** A comunicação ao vivo só vai do servidor para o navegador, e a reconexão já vem pronta.

**Biblioteca padrão no lugar de framework.** O `net/http` cobre rotas com método e parâmetro e a proteção contra requisições de outros sites. O `pgx` é a única dependência direta em Go.

## Modo demonstração

Com `DEMO_MODE=true`, a área do estúdio ganha o botão "Ver como estúdio", que abre a agenda sem senha.

- **Só leitura:** a sessão de visita recebe 403 em qualquer alteração.
- **Dados mascarados no servidor:** o nome e o telefone completos nunca chegam ao navegador do visitante.
- **Tente quebrar:** um botão na página de reserva dispara 60 reservas simultâneas no servidor e mostra a resposta de cada uma. O teste usa a mesma trava e a mesma restrição da agenda, em tabelas e conexões separadas, com limite por visitante.
- **Renovação diária:** na virada do dia, no fuso do estúdio, todas as reservas são apagadas e os exemplos voltam para as próximas duas semanas.

A limpeza só funciona em bancos criados como demonstração. Se `DEMO_MODE` for ligado em um banco com outros dados, o servidor não inicia e nada é apagado.

## Visual

O dia é uma régua e um fio de prumo desce até a hora escolhida. As decisões e as referências estão em [docs/design.md](docs/design.md). As fontes Anybody e Familjen Grotesk usam a licença OFL, incluída em `web/public/fonts`.

## Testes

Cada teste de API cria um schema próprio no banco e o apaga no fim. Sem `TEST_DATABASE_URL`, eles são pulados. No PowerShell:

```powershell
$env:TEST_DATABASE_URL = "postgres://agenda:agenda@127.0.0.1:5433/agenda"
go test ./...
```

O principal dispara 60 reservas ao mesmo tempo para períodos sobrepostos e exige uma criada e 59 recusadas.

## Produção

O `Dockerfile` gera uma imagem com um único executável. Configure `DATABASE_URL`, `ADMIN_PASSWORD` e `BEHIND_PROXY=true` (e `DEMO_MODE=true` se for a versão de portfólio), sempre atrás de um proxy com HTTPS. As demais variáveis estão em `.env.example`; `STUDIO_NAME` e `TIME_ZONE` também podem ser alteradas.

### Railway

O `railway.json` já aponta para o `Dockerfile` e para a verificação de saúde em `/healthz`.

1. Crie um projeto a partir do repositório no GitHub.
2. Adicione um banco PostgreSQL ao projeto.
3. No serviço da aplicação, defina `DATABASE_URL=${{Postgres.DATABASE_URL}}`, `ADMIN_PASSWORD`, `BEHIND_PROXY=true`, `CLIENT_IP_HEADER=X-Real-IP` e `DEMO_MODE=true`. Não use as variáveis sugeridas pelo painel: elas vêm do `.env.example` e trazem a senha de teste.
4. Em Networking, gere o domínio público apontando para a porta 8080.

O Railway informa o IP do visitante em `X-Real-IP`. Sem `CLIENT_IP_HEADER`, o limite de tentativas de senha e de reservas não funciona lá.

## Limites atuais

- Um estúdio e uma senha de administração por instalação.
- Serviços, equipe e expediente são alterados direto no banco.
- Feriados não são reconhecidos; é preciso bloquear o dia.
- Não há envio de confirmação, lembrete nem pagamento.
- O limite de tentativas fica em memória, separado por instância.
