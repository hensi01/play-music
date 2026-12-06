# Mi Ritmo — Backend + UI

Mi Ritmo é um player web de música estilo Spotify, self-hosted, com interface
em português brasileiro, tema escuro, sidebar, player inferior fixo, player em
tela cheia, playlists, curtidas, histórico, busca e letras sincronizadas.

**Catálogo gratuito:** clientes podem criar conta e entrar com telefone; todo
usuário autenticado pode acessar todas as músicas e categorias. Playlists,
curtidas, histórico e recomendações são individuais. A tela Para você usa
escutas qualificadas e curtidas, com sugestões recentes quando não há histórico.
O perfil considera até 5.000 escutas da própria conta, com maior peso para as
recentes e retornos decrescentes para repetições. Artista, álbum, gênero e
categorias aproximam músicas relacionadas; escutas dos últimos sete dias são
temporariamente reduzidas nas sugestões para dar espaço a descobertas.

Este repositório contém:

- **Backend em Go** (`main.go` + `internal/`) — API REST, varredura da biblioteca
  (S3-compatible — MinIO), stream via URL temporária assinada e
  transcodificação de formatos não-nativos com ffmpeg,
  artwork (inclui upload de foto por álbum), autenticação JWT,
  usuários e controle de acesso ao catálogo gratuito.
- **UI vanilla JS** (`web/assets/`) — embutida no binário via `go:embed` e
  servida na raiz do mesmo domínio. Inclui página de administração (`#/admin`).

## Requisitos

- Go 1.26+ (build) — ou Docker para rodar o container.
- PostgreSQL (único banco suportado — **sem SQLite**).
- Bucket S3-compatible (produção: **MinIO**) com a biblioteca de músicas.
- ffmpeg (para transcodificação de formatos não-nativos).

## Configuração

Toda a configuração vem do ambiente (variáveis com prefixo `ND_` + `DATABASE_URL`).
O `.env` **não é versionado** — use o modelo `.env.example` (copie para `.env` e
preencha os valores reais):

| Variável | Descrição |
| --- | --- |
| `ND_ADMINUSERNAME` / `ND_ADMINPASSWORD` | Credenciais do administrador (fonte única) |
| `DATABASE_URL` | Conexão PostgreSQL (`postgres://...`) |
| `ND_MUSICFOLDER` | URL S3 da biblioteca; quando presente, prevalece sobre `ND_S3_*` e `MINIO_*`. |
| `ND_S3_ENDPOINT`, `ND_S3_ACCESSKEY`, `ND_S3_SECRETKEY`, `ND_S3_BUCKET`, `ND_S3_REGION`, `ND_S3_SECURE` | Conexão com o armazenamento S3 compatível; use HTTPS para a URL assinada ser acessível no navegador. |
| `ND_STREAM_URL_TTL` | Validade das URLs assinadas do MinIO (padrão `1h`, máximo `168h`) |
| `ND_REDIS_ENABLED`, `ND_REDIS_URL` | Cache opcional de artwork (fallback: disco) |
| `ND_FRONTEND_BASEURL` | URL base da API vista pelo navegador (injetada em `index.html` → `window.__APP_CONFIG__.baseURL`). Vazia = mesmo domínio do frontend |
| `ND_SITE_URL` | URL pública canônica do app, sem barra final (padrão `https://miritmo.nuvexaia.online`). Alimenta `<link rel=canonical>`, Open Graph, `sitemap.xml`, `robots.txt` e `llms.txt`; quando `ND_COUNTRY_URLS` estiver definida, fica exclusivo para o painel admin e seletor de país |
| `ND_COUNTRY_URLS` | Mapa opcional de domínios dedicados por país (`br=https://brmiritmo.nuvexaia.online,mx=https://mxmiritmo.nuvexaia.online,co=https://comiritmo.nuvexaia.online`). Separa os usuários por subdomínio e isola o painel admin em `ND_SITE_URL` |
| `ND_ADS_HOST` | Host do parceiro que serve os criativos de anúncio (padrão `ads.nuvexaia.online`). É o único host aceito no painel, tanto em `/embed/…` (player do parceiro) quanto em uma URL direta de imagem; também é o destino das chamadas de impressão/clique |
| `ND_ADS_VERIFY_DISABLED` | `true` desliga a conferência "o criativo ainda existe?" feita ao salvar anúncios (útil em redes fechadas e nos testes; padrão `false`) |
| `ND_SCANNER_SCHEDULE` | Agendamento da varredura (ex.: `@every 1h`) |
| `ND_SCANNER_DELETE_MISSING` | Remove do catálogo arquivos ausentes após uma listagem completa; padrão `false` para proteger o catálogo ao trocar de bucket |
| `ND_FFMPEGPATH` | Caminho do ffmpeg (opcional se estiver no PATH) |
| `ND_PORT`, `ND_ADDRESS`, `ND_LOGLEVEL` | HTTP server |
| `ND_TRANSCODINGCACHESIZE`, `ND_IMAGECACHESIZE` | Limites de cache em disco |

## Como rodar

```bash
# Local
go build -o play-music .
./play-music          # (variáveis do ambiente carregadas, ex.: dotenv)

# Docker
docker compose up -d --build
```

No primeiro boot as migrations criam o schema no Postgres e a varredura inicial
indexa o bucket (músicas e capas). O servidor escuta em
`ND_ADDRESS:ND_PORT` (padrão `0.0.0.0:4533`), servindo a UI e a API juntas.

## API

Autenticação de clientes: `POST /auth/login` com `{phone}` (**somente o telefone**,
aceito com ou sem máscara; desconhecido → 401). O login administrativo fica em
uma página separada (`/admin/login`) e usa `POST /auth/admin/login` com
`{username, password}`.
Por compatibilidade, integrações antigas ainda podem enviar credenciais
administrativas a `POST /auth/login`.
→ `{token, id, name, phone, isAdmin}`. O JWT viaja no header
`X-ND-Authorization: Bearer <token>` (ou `?jwt=` em URLs de `<img>`/`<audio>`);
o header de resposta pode trazer um token renovado.

O administrador inicial é criado no primeiro boot a partir de
`ND_ADMINUSERNAME`/`ND_ADMINPASSWORD`.

Cadastro gratuito: `POST /api/register` com `{phone}`.

Rotas principais (todas exigem JWT, exceto `/auth/login` e `/api/register`):

- `GET /api/me`, `GET /api/settings`, `GET /api/home`, `GET /api/search?q=`, `GET /api/categories`
- `GET /api/albums`, `GET /api/albums/{id}`, `GET /api/artists`, `GET /api/artists/{id}`, `GET /api/songs/{id}`
- Recomendações: `GET /api/recommendations`, `POST /api/me/listens` com `{songId, playId}` após escuta qualificada.
- Playlists pessoais: `GET|POST /api/playlists`, `GET|PUT|DELETE /api/playlists/{id}`,
  `POST /api/playlists/{id}/tracks` (só músicas liberadas), `DELETE /api/playlists/{id}/tracks/{entryId}`,
  `PUT /api/playlists/{id}/tracks` (reordenação `{from, to}`)
- `GET /api/me/liked`, `PUT|DELETE /api/me/liked/{id}` (por usuário)
- `GET /api/me/history`, `POST /api/me/history/{id}` (por usuário)
- `GET|PUT /api/queue` (por usuário)
- `GET /api/lyrics/{id}`, `GET /api/artwork/{id}?size=N`, `GET /api/stream/{id}?format=mp3`
  (formatos nativos → 302 para URL assinada do MinIO/S3; `format=mp3` ou
  formato não-nativo → transcode via ffmpeg)

Admin (JWT + `is_admin`):

- `GET|POST /api/admin/users`, `PUT|DELETE /api/admin/users/{id}` (criar/editar
  clientes com telefone; o cliente entra só com o telefone)
- `GET|POST /api/admin/categories`, `GET|PUT|DELETE /api/admin/categories/{id}`
  (organização de músicas nas categorias)
- `GET /api/admin/albums`, `GET /api/admin/artists`
- Com sessão administrativa, `DELETE /api/admin/playlists/{id}` exclui uma playlist
  de qualquer usuário e preserva as faixas no catálogo.
- Com sessão administrativa, `DELETE /api/admin/artists/{id}` exclui o artista,
  todas as faixas vinculadas e seus áudios ativos no MinIO. As playlists que
  incluíam essas faixas são preservadas.
- `POST /api/admin/albums/{id}/photo` (multipart `photo`, máx 15MB),
  `DELETE /api/admin/albums/{id}/photo` (volta à capa embutida)
- `POST /api/scan` (varredura manual)

## Separação por subdomínios na Coolify

Para que cada país tenha seu próprio subdomínio de usuários mantendo o painel administrativo exclusivamente no domínio principal em **uma única instância** do `play-music`:

1. **DNS (Cloudflare ou provedor DNS)**: crie registros `A`/`CNAME` apontando para o servidor da Coolify para os quatro domínios de nível 1:
   - `miritmo.nuvexaia.online` (domínio principal: seletor de países em `/` + painel admin em `/admin` e `/admin/login`)
   - `brmiritmo.nuvexaia.online` (catálogo do Brasil)
   - `mxmiritmo.nuvexaia.online` (catálogo do México)
   - `comiritmo.nuvexaia.online` (catálogo da Colômbia)
2. **Coolify → Application → General → Domains**: cadastre todos os domínios separados por vírgula apontando para a mesma porta `4533`:
   `https://miritmo.nuvexaia.online,https://brmiritmo.nuvexaia.online,https://mxmiritmo.nuvexaia.online,https://comiritmo.nuvexaia.online`
3. **Coolify → Environment Variables**:
   ```env
   ND_SITE_URL=https://miritmo.nuvexaia.online
   ND_COUNTRY_URLS=br=https://brmiritmo.nuvexaia.online,mx=https://mxmiritmo.nuvexaia.online,co=https://comiritmo.nuvexaia.online
   ND_FRONTEND_BASEURL=
   ```
4. **Coolify → Health Check**: use `/healthz` na porta `4533`.
5. **Cloudflare (se proxy ativo)**: mantenha **SSL/TLS = Full (strict)** para evitar loop de redirecionamento com o Traefik da Coolify.

Com `ND_COUNTRY_URLS` ativa:
- Nos subdomínios de país, `/admin`, `/admin/login`, `/auth/admin/login`, `/api/admin/*` e `/docs/` retornam `404`, e o catálogo, login (`/login`), SEO, `sitemap.xml`, `robots.txt`, `manifest.webmanifest` e Web Push ficam isolados por origem.
- No domínio principal, `/` exibe o seletor de países e o painel administrativo + APIs admin (inclusive `music-down-play`) continuam em `/admin`, `/admin/login` e `/api/admin/*`.
- Links antigos com prefixo (`/{país}/...`) respondem com `301` para o subdomínio correspondente sem prefixo.

## SEO

As páginas públicas têm URL real e HTML renderizado no servidor, então um
rastreador lê título, descrição, canonical e dados estruturados sem executar
JavaScript:

- `/{país}` — início de um catálogo (`/br`, `/mx`, `/co`).
- `/{país}/{song|album|artist|category}/{id}` — ficha da entidade, com
  JSON-LD `MusicRecording`, `MusicAlbum`, `MusicGroup` e `BreadcrumbList`.
- `/robots.txt`, `/sitemap.xml` e `/sitemaps/{país}/{n}.xml` — descoberta
  gerada a partir do catálogo no momento da requisição.
- `/llms.txt` — resumo do site para sistemas de IA. O Google não lê esse
  arquivo; ele existe como opção de baixo custo, não como fator de ranking.

Rotas que dependem de estado do cliente (busca, biblioteca, configurações,
painel administrativo) respondem com `noindex, follow` e não entram no sitemap.
O domínio usado em canonical, Open Graph e sitemap vem de `ND_SITE_URL`.

## Estrutura

```
main.go                 (inicialização, migrations, cron, HTTP server)
internal/config/        (leitura do .env)
internal/db/            (pgxpool + migrations SQL embutidas)
internal/store/         (repositórios PostgreSQL + controle de acesso)
internal/storage/       (cliente S3-compatible — MinIO)
internal/scanner/       (varredura do bucket: áudio e capas)
internal/metadata/      (tags via dhowden/tag + ffprobe)
internal/stream/        (URLs assinadas MinIO/S3 + transcode de formato)
internal/artwork/       (capas: resize + cache disco/Redis + upload de foto)
internal/lyrics/        (letras embutidas + .lrc sincronizadas)
internal/phone/         (normalização/máscara de telefone BR)
internal/auth/          (JWT HS256, bootstrap do admin via env, login telefone/usuário)
internal/server/        (mux, middlewares CORS/auth/admin, handlers, static)
web/embed.go            (UI embutida)
web/assets/             (front end vanilla JS + página de administração)
```

## Observação

Para servir a UI junto com a API no mesmo domínio (sem `baseURL`), basta hospedar
os arquivos de `web/assets/` na raiz de um domínio/rota que faça proxy para o
backend (`/api`, `/auth`, `/rest`, etc.).

## Remoção de karaokê em instalações existentes

Antes de iniciar esta versão, pare todas as instâncias da aplicação e carregue
as variáveis normais do ambiente. Execute `go run ./cmd/remove-karaoke` para
listar os objetos cadastrados e, após conferir a lista, execute
`go run ./cmd/remove-karaoke --apply`. O comando impede a exclusão de caminhos
usados por músicas, verifica cada objeto removido e só então exclui os registros.
Se falhar, mantenha a aplicação parada e execute novamente; objetos já ausentes
são aceitos. A migração 0010 só avança quando não restam registros de karaokê.

### Notificações Web Push

Para ativar o relay, configure no ambiente `PUSH_PROVIDER=relay`, `RELAY_APP_ID`,
`RELAY_APP_SECRET` e `RELAY_VAPID_PUBLIC_KEY`. `RELAY_BASE_URL` é opcional e
usa https://vapid.party por padrão. Nunca exponha a chave secreta no navegador.
Em Configurações, cada usuário pode ativar ou desativar notificações no próprio
dispositivo. Administradores enviam avisos na aba Notificações. O serviço aceita
até 150 inscrições ativas e lotes de até 100 destinatários; enfileiramento não
comprova entrega. No iOS, instale o aplicativo na tela de início antes de ativar.

Administradores podem programar o envio para uma data e hora local e cancelar
agendamentos pendentes. O servidor armazena o horário em UTC e retoma os
agendamentos pendentes após reinício. Um envio interrompido ou com resposta
incerta é marcado para revisão; não é repetido automaticamente.

## Documentação e chaves de API

A documentação interativa pública está disponível em `/docs/`; o contrato OpenAPI
está em `/docs/openapi.json`. A documentação não precisa de autenticação para ser
consultada. As rotas de usuário utilizam o JWT emitido em `/auth/login`. As rotas
administrativas aceitam o JWT emitido em `/auth/admin/login`. Consulte o contrato
OpenAPI para identificar as operações que também aceitam `X-API-Key`.

No painel **Administração → Chaves API**, um administrador autenticado pode criar
ou revogar chaves. O segredo é exibido somente no momento da criação; armazene-o
com segurança. Cada chave pode criar e revogar outras chaves. Ao revogar uma
chave comprometida, revise e revogue
separadamente quaisquer outras chaves que possam ter sido criadas por ela.

Uma chave deixa de funcionar se for revogada, se seu proprietário deixar de ser
administrador ou se a conta for removida. Administradores não precisam ativar
notificações para acessar o aplicativo ou usar chaves. Ela não autentica as rotas de usuário. Para testar
no Swagger, clique em **Authorize** e informe a chave no campo `X-API-Key`.
As rotas públicas de login e cadastro continuam públicas.
