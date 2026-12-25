# debrid-sync

CLI deterministica in Go (zero dipendenze esterne) che accetta un **magnet link**, un **file `.torrent`/`.magnet` locale** o un **URL HTTP(S)** di un torrent, lo elabora tramite le **API Real-Debrid v1.0** e scarica i file risultanti in modo affidabile.

## Installazione

Richiede Go 1.22+.

### 1. Via `go install` (binario + skill agenti)

```bash
go install github.com/nicchia-code/debrid-sync@latest
debrid-sync install-skills
```

### 2. Via script `install.sh` (tutto in un comando)

Da remoto:

```bash
curl -fsSL https://raw.githubusercontent.com/nicchia-code/debrid-sync/main/install.sh | bash
```

Oppure da checkout locale:

```bash
./install.sh
```

Opzioni di `install.sh`:
- `--skills-only` — installa solo la skill per gli agenti
- `--bin-only` — installa solo il binario `debrid-sync`
- `--link` — crea symlink verso `skills/debrid-sync` invece di copiare (solo da checkout locale)
- `--agent antigravity,agy,omp,agents` — filtra gli agenti target
- `--uninstall` — rimuove skill e binario
- `--dry-run` — mostra le operazioni senza modificare il disco

### Directory skill installate

`debrid-sync install-skills` (e `install.sh`) installano la skill incorporata (`skills/debrid-sync/SKILL.md`) in:

| Agente | Percorso |
| ------ | -------- |
| Antigravity | `~/.gemini/config/skills/debrid-sync/SKILL.md` |
| AGY CLI | `~/.gemini/antigravity-cli/skills/debrid-sync/SKILL.md` |
| OMP (Oh My Pi) | `~/.omp/agent/skills/debrid-sync/SKILL.md` |
| Shared Agents | `~/.agents/skills/debrid-sync/SKILL.md` |

## Flusso deterministico

1. **Risoluzione input**:
   - `magnet:?xt=urn:btih:...` (o `btmh`) → inviato a `POST /torrents/addMagnet`
   - File locale `.torrent` (o `file://...`) → caricato via `PUT /torrents/addTorrent`
   - File locale `.magnet` → letto e trattato come magnet
   - URL `http://` o `https://` → scaricato e classificato (gestisce anche redirect `3xx` verso `magnet:`)
2. **Attesa e selezione file**:
   - Polling su `GET /torrents/info/{id}` fino a `waiting_files_selection` (o `downloaded`), con fail-fast sugli stati terminali (`magnet_error`, `error`, `virus`, `dead`).
   - I file vengono ordinati per ID crescente e filtrati deterministicamente (`--ext`, `--exclude-ext`, `--min-size`, `--max-size`; di default tutti i file).
   - Invio esplicito degli ID via `POST /torrents/selectFiles/{id}`.
3. **Unrestrict & Download**:
   - Polling fino a `downloaded`, poi `POST /unrestrict/link` in ordine per ogni link generato.
   - Download concorrente (`--concurrency`) con scrittura atomica (`<file>.part` → rename finale), **resume HTTP `Range`**, verifica della dimensione e skip idempotente dei file già completi.
   - Opzione `--cleanup` / `--cleanup-on-error` per rimuovere il torrent dall'account Real-Debrid.

## Build locale e test

```bash
make test
make vet
make build
```

## Utilizzo

Imposta la tua API key Real-Debrid (ottenibile da https://real-debrid.com/apitoken):

```bash
export REALDEBRID_API_KEY="IL_TUO_TOKEN"
```

### Esempi

```bash
# Scarica tutti i file da un magnet link nella cartella ./downloads
debrid-sync -o ./downloads "magnet:?xt=urn:btih:..."

# Da un file .torrent locale
debrid-sync -o ./downloads ./ubuntu.torrent

# Da un URL di un .torrent (o che fa redirect a un magnet)
debrid-sync -o ./downloads "https://example.com/file.torrent"

# Filtra solo .mkv e .srt sopra i 50MB, rimuovendo il torrent da RD a fine download
debrid-sync -o ./downloads --ext .mkv,.srt --min-size 50MB --cleanup "magnet:?xt=urn:btih:..."

# Modalità scripting / agenti: JSON deterministico su stdout, log silenziati su stderr
debrid-sync -q --json -o ./downloads "magnet:?xt=urn:btih:..."

# Dry-run: seleziona e genera i link diretti senza scaricare
debrid-sync --dry-run "magnet:?xt=urn:btih:..."

# Installa o aggiorna la skill per gli agenti
debrid-sync install-skills
```

## Exit codes

| Codice | Significato |
| ------ | ----------- |
| `0` | Successo |
| `1` | Errore di esecuzione / rete / download |
| `2` | Argomenti CLI o configurazione non validi |
| `3` | Errore restituito dalle API Real-Debrid |
| `130` | Interrotto da segnale (`SIGINT` / `SIGTERM`) |
