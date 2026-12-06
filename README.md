# Organizador

Aplicativo local e portátil para transformar um SSD em uma biblioteca pessoal de estudos, com navegação, reprodução e organização de arquivos multimídia, documentos e cursos — tudo funcionando offline, sem conta e sem dependência de nuvem.

## Visão geral

O projeto foi concebido para pessoas que guardam materiais de estudo em um SSD e desejam acessar tudo de forma simples, rápida e organizada em computadores Windows 10/11. A aplicação funciona como uma biblioteca digital local: cataloga arquivos automaticamente, organiza cursos e materiais, preserva progresso, permite leitura de PDFs/EPUBs, reprodução de vídeos, fotos e música, além de manter buscas e anotações em um ambiente privativo.

Este repositório centraliza a documentação e o planejamento de desenvolvimento do produto, que segue uma arquitetura de backend em Go, frontend em React + Vite e banco SQLite local.

## Status do projeto

Fases 0, 1 e 2 implementadas. A varredura coleta dimensões e EXIF disponível, ordena fotos por data, gera miniaturas de 320 px e 1080 px e conta páginas de PDFs. A interface oferece grade, visualizador de fotos com zoom, setas e tela cheia, e leitor PDF.js com índice, busca textual, progresso, marcadores, destaques e anotações persistidos localmente. Os testes Go e o build TypeScript passaram. O aceite de 50 mil arquivos da Fase 1 foi executado antes desta fase; as Fases 3–7 continuam planejadas.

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
- ffmpeg e ffprobe (para transcodificação e metadados, quando aplicável)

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

O scanner usa workers limitados e hash parcial (tamanho, primeiros e últimos 64 KiB). Em uma nova varredura, arquivos com mesmo tamanho e data de modificação não são reprocessados. Itens ausentes só são marcados como removidos após uma varredura completa sem erros. Os endpoints locais incluem `POST /api/scan`, `GET /api/scan/events` (SSE), `GET /api/items?type=&folder=&page=&pageSize=`, `GET /api/items/{id}`, `GET /api/folders`, `GET /media/{id}` (com suporte a HTTP Range), `GET /thumb/{id}?size=320|1080` e as rotas `/api/pdf/{id}/progress` e `/api/pdf/{id}/annotations` para persistir leitura e anotações.

## Roadmap

O projeto segue a seguinte sequência de desenvolvimento:

- Fase 0: base da aplicação, configuração, banco e estrutura inicial
- Fase 1: catálogo, varredura e navegação
- Fase 2: fotos e PDFs
- Fase 3: vídeo e cursos
- Fase 4: livros e EPUBs
- Fase 5: música, busca e organização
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
