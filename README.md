# Organizador

Aplicativo local e portátil para transformar um SSD em uma biblioteca pessoal de estudos, com navegação, reprodução e organização de arquivos multimídia, documentos e cursos — tudo funcionando offline, sem conta e sem dependência de nuvem.

## Visão geral

O projeto foi concebido para pessoas que guardam materiais de estudo em um SSD e desejam acessar tudo de forma simples, rápida e organizada em computadores Windows 10/11. A aplicação funciona como uma biblioteca digital local: cataloga arquivos automaticamente, organiza cursos e materiais, preserva progresso, permite leitura de PDFs/EPUBs, reprodução de vídeos, fotos e música, além de manter buscas e anotações em um ambiente privativo.

Este repositório centraliza a documentação e o planejamento de desenvolvimento do produto, que segue uma arquitetura de backend em Go, frontend em React + Vite e banco SQLite local.

## Status do projeto

Fases 0 a 5 implementadas. Além de catálogo, fotos, PDFs, vídeos, cursos e EPUBs, a Fase 5 adiciona leitura de tags ID3 e capas de áudio, biblioteca agrupada por artista/álbum, playlists e mini-player com fila e posição salvas localmente. A busca global usa FTS5 para nome, título, autor, metadados de música, tags e texto de PDF/EPUB; o conteúdo indexado tem limite fixo de 1 MiB por arquivo, e a interface lista os documentos que excederem esse limite. Tags, favoritos e coleções manuais também ficam no SQLite local. Tudo permanece offline. As Fases 6–7 continuam planejadas. Os aceites com arquivos reais devem ser conferidos na unidade de destino; a validação com curso real também depende de ffmpeg e ffprobe disponíveis.

## Objetivos principais

- Catalogar arquivos do SSD de forma incremental e segura
- Navegar por pastas, tipos de mídia e cursos
- Reproduzir vídeos, fotos, música, PDFs e EPUBs no ambiente local
- Salvar progresso de leitura e reprodução
- Buscar por nome, metadados e texto extraído de documentos
- Manter a organização, anotações, favoritos e tags sem depender de internet
- Funcionar como um aplicativo portátil, sem instalador e sem conta de usuário

## Funcionalidades previstas

### Biblioteca e catálogo
- Varredura automática da raiz escolhida pelo usuário
- Organização por tipo: foto, vídeo, áudio, PDF, EPUB, cursos e outros
- Catalogação incremental com atualização de arquivos alterados
- Suporte a pastas, coleções e cursos
- Deteção de duplicados por hash parcial

### Visualização e leitura
- Grade/timeline de fotos por data, miniaturas, EXIF, zoom, tela cheia e navegação por setas
- Reprodução de vídeos com seek, legendas, tela cheia e retomada
- Player de música com fila e mini-player persistente
- Leitura com PDF.js: índice, busca textual, progresso, marcadores, destaques e anotações persistidos
- Página de “Continuar assistindo/lendo” com retomada automática

### Organização e estudo
- Favoritos, tags e coleções manuais
- Notas com marcação de tempo em vídeos
- Histórico de estudo e estatísticas
- Busca global por nome, metadados e conteúdo de documentos
- Ajuste de configurações do ambiente e da biblioteca

## Arquitetura proposta

### Vídeo e cursos (Fase 3)

- O servidor transmite vídeos em `GET /media/{id}`, com suporte a HTTP Range para buscar durante a reprodução.
- `ffprobe` (ao lado do executável ou no `PATH`) lê duração, codecs, capítulos, trilhas de áudio e legendas. `ffmpeg` gera capas e sprites WebVTT, converte legendas e transcodifica vídeos incompatíveis para MP4 sob demanda. A transcodificação fica em `data/cache/transcodes/` e é invalidada quando o arquivo de origem muda.
- O player salva a posição periodicamente em `data/catalogo.db`, retoma a aula, toca automaticamente a próxima aula e permite escolher velocidade, legendas e capítulos. Atalhos: Espaço, ←/→ (10 segundos), F (tela cheia), M (mudo) e P (Picture-in-Picture).
- A primeira pasta forma o curso. `Cursos`, `Courses`, `Treinamentos`, `Trainings`, `Videoaulas` e `Classes` são agrupadores reconhecidos para cursos no nível seguinte. Pastas internas são módulos; aulas são ordenadas naturalmente. Materiais acompanham o módulo e legendas externas com o mesmo nome-base são associadas à aula. Sem `curso.json`, capas com os nomes `capa.jpg`, `capa.png`, `cover.jpg`, `cover.png` ou `thumbnail.jpg` são detectadas automaticamente.
- Um arquivo opcional `curso.json` na pasta do curso substitui título, descrição, capa e ordem. Exemplo:

```json
{
  "title": "Química orgânica",
  "description": "Aulas preparatórias",
  "cover": "capa.jpg",
  "order": 1,
  "modules": [{ "path": "Módulo 1", "title": "Fundamentos", "order": 1 }],
  "lessons": [{ "path": "Módulo 1/Aula 1.mp4", "title": "Ligações químicas", "order": 1 }]
}
```

- A API inclui `GET /api/home`, `GET /api/courses`, `GET /api/courses/{id}`, `GET|PUT /api/videos/{id}/progress`, rotas de legendas e `GET /api/videos/{id}/transcoded`.

### Livros e EPUB (Fase 4)

- A estante consulta `GET /api/books`; arquivos EPUB exibem título, autor e capa declarados no OPF, além de estado e percentual de leitura. Outros formatos já classificados como e-book aparecem na estante, mas ainda não abrem no leitor.
- O leitor usa `GET /api/ebooks/{id}` para metadados e índice, `GET /api/ebooks/{id}/chapters/{index}` para o texto do capítulo e `GET /api/ebooks/{id}/search?q=...` para buscar no conteúdo. O texto é apresentado em blocos seguros, com localizadores CFI compatíveis com essa leitura.
- `GET|PUT /api/ebooks/{id}/progress` persiste CFI, capítulo, percentual e preferências. `GET|POST|DELETE /api/ebooks/{id}/annotations` mantém marcadores, notas e destaques coloridos. `GET /api/ebooks/{id}/cover` entrega a capa extraída do EPUB.
- A migração SQLite `5` cria `ebook_progress` e `ebook_annotations`; o caminho da biblioteca é validado antes da abertura do arquivo, e as entradas ZIP não são extraídas no disco.

### Música, busca e organização (Fase 5)

- A varredura lê tags ID3v2 e ID3v1 de áudio MP3 e mantém título, artista, álbum, número da faixa, gênero, ano e capa embutida no catálogo local. A biblioteca de música agrupa por álbum e oferece filtros por artista/álbum.
- A fila e a posição atual do mini-player são guardadas no SQLite do SSD. Playlists nomeadas e suas faixas também são persistidas no catálogo e podem ser reabertas.
- A busca global usa FTS5 em nome, título, autor/artista, metadados de música, tags e texto de PDFs/EPUBs. Os resultados são agrupados por tipo e ordenados por relevância, com trechos de texto quando disponíveis.
- O conteúdo extraído de cada PDF ou EPUB é limitado a **1 MiB**. A tela de busca informa, com caminho e nome, quais arquivos excederam o limite. PDFs sem texto extraível continuam pesquisáveis pelo nome e pelos metadados; OCR permanece fora do escopo.
- Favoritos, tags e coleções manuais podem ser gerenciados na tela “Busca e organização”. A migration SQLite `6` adiciona os dados de áudio, FTS5 e as tabelas de organização ao catálogo existente.
- Rotas locais principais: `GET /api/music` e `/api/music/player-state`, `PUT /api/music/player-state`, `/api/playlists`, `/api/search?q=...`, `/api/search/index-status`, `/api/favorites`, `/api/tags` e `/api/collections`.

### Backend
- Go 1.22+
- API HTTP em `net/http`
- SQLite com FTS5 e persistência local
- Scanner/catálogo e processamento de mídia
- Streaming de arquivos com suporte a `Range`
- Segurança local com bind em `127.0.0.1`, token de sessão e validação de caminhos

### Frontend
- React
- Vite
- TypeScript
- Tailwind CSS
- Zustand e TanStack Query para estado e dados da interface

### Persistência e dados
- Banco em `data/catalogo.db`
- Miniaturas em `data/thumbs/`
- Arquivos do usuário armazenados junto ao executável
- Backups e checagem de integridade para resiliência

## Estrutura de diretórios planejada

```text
organizador/
├── src/
│   ├── cmd/app/       # inicialização Go e frontend embutido
│   ├── internal/
│   │   ├── api/       # home SPA e /healthz
│   │   ├── config/    # caminhos portáteis e raiz da biblioteca
│   │   └── db/        # SQLite e migrations
│   └── web/           # React, TypeScript e Vite
├── .github/workflows/ # CI de build e testes
├── specs/
├── LICENSE
├── Plano de Implementação.md
├── README.md
```

## Requisitos

### Sistema operacional
- Windows 10 ou 11

### Ambiente de desenvolvimento
- Go 1.22+
- Node.js 18+
- npm ou pnpm
- ffmpeg e ffprobe ao lado do executável ou no `PATH` (para miniaturas, metadados, legendas e transcodificação de vídeo)

## Como executar

Requisitos para compilar: Go 1.22+ e Node.js 20+. A partir da raiz do repositório, instale as dependências do frontend e gere o bundle embutido; em seguida, compile a aplicação:

```powershell
cd src/web
npm install
npm run build
cd ..
go test ./...
go build -o .\biblioteca.exe .\cmd\app
```

Em `src`, abra `biblioteca.exe`. O servidor escuta somente em `127.0.0.1`, escolhe uma porta livre e abre a home no navegador padrão. O catálogo é criado em `src/data/catalogo.db` ao lado do executável. A raiz inicial da biblioteca é a pasta do aplicativo; ela pode ser definida pelo valor `libraryRoot` em `src/data/config.json` ou pela variável de ambiente `BIBLIOTECA_ROOT` (que tem precedência). O mesmo arquivo aceita `excludedFolders`, uma lista de pastas relativas à raiz da biblioteca (ou caminhos absolutos) para ignorar. `$RECYCLE.BIN`, `System Volume Information` e a pasta do aplicativo são ignoradas automaticamente quando estiverem dentro da raiz escolhida.

### Fluxo esperado
1. Compilar e abrir a aplicação
2. Definir a raiz da biblioteca em `data/config.json` ou `BIBLIOTECA_ROOT`
3. Abrir “Explorar biblioteca” e iniciar “Varrer biblioteca”
4. Acompanhar o progresso e navegar pelos arquivos por pasta ou tipo

O scanner usa workers limitados e hash parcial (tamanho, primeiros e últimos 64 KiB). Em uma nova varredura, arquivos com mesmo tamanho e data de modificação não são reprocessados. Itens ausentes só são marcados como removidos após uma varredura completa sem erros. Os endpoints locais incluem `POST /api/scan`, `GET /api/scan/events` (SSE), listagem e detalhe do catálogo, `GET /media/{id}` com HTTP Range, `GET /thumb/{id}?size=320|1080`, leitura persistente em `/api/pdf/{id}/progress` e `/api/pdf/{id}/annotations`, cursos em `/api/courses` e progresso de vídeo em `/api/videos/{id}/progress`.

## Roadmap

O projeto segue a seguinte sequência de desenvolvimento:

- Fase 0: base da aplicação, configuração, banco e estrutura inicial
- Fase 1: catálogo, varredura e navegação
- Fase 2: fotos e PDFs
- Fase 3: vídeo e cursos
- Fase 4: livros e EPUBs (implementada; aceite de persistência coberto por teste)
- Fase 5: música, busca e organização (implementada)
- Fase 6: estudo, estatísticas e refinamento
- Fase 7: empacotamento e release

## Documentação de especificação

A base funcional e técnica do produto está documentada nos arquivos em `specs/`:

- `specs/spec.md` — especificação funcional e regras de domínio
- `specs/plan.md` — plano de implementação e arquitetura
- `specs/tasks.md` — organização das tarefas do projeto
- `specs/constitution.md` — princípios e diretrizes do produto

## Licença

Este projeto está sob a licença indicada no arquivo `LICENSE`.

## Observações

- O sistema foi pensado para operar offline e preservar privacidade
- O uso é local apenas em `127.0.0.1`
- O objetivo principal é transformar um SSD em uma biblioteca de estudo portátil, confiável e fácil de manter
