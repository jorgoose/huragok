<p align="center">
  <img src=".github/huragok.png" alt="huragok logo" width="280" />
</p>

<h1 align="center">huragok</h1>

<p align="center">
  One prompt or image, every 3D model, side by side.<br><br>
  <code>huragok create --from concept.png --faces 60000 && huragok view</code>
</p>

huragok is a CLI that sends one text prompt or one image to many 3D generation models at once (Tencent Hunyuan3D, Meshy, Tripo, Rodin, Microsoft TRELLIS.2, ByteDance Seed3D and anything else on [fal.ai](https://fal.ai/explore/3d)), puts the results on one page so you can compare them, and turns the one you pick into a game-ready GLB. Vendors' own CLIs and MCP servers each talk to one vendor; huragok is the neutral one, built to be called by you or by an AI coding agent.

Named after the <a href="https://www.halopedia.org/Huragok">Huragok</a> (Engineers) from Halo — creatures that fabricate complex objects out of thin air.

<p align="center">
  <img src=".github/compare.png" alt="huragok view: the huragok logo turned into 3D by Tripo, TRELLIS.2, Rodin and Tripo H3.1 side by side, with time, cost, triangles and size under each" />
</p>

That's `huragok view` after sending the logo to four models: direct Tripo, then TRELLIS.2, Rodin and Tripo H3.1 through fal with `--faces 60000 --max-texture 2048`. The three fal models cost about $1.00 together and finished within 105 seconds. TRELLIS.2 lost the colors and detached the terminal, and you only find that out by trying your own input.

## The logo, in 3D

<p align="center">
  <img src=".github/huragok-3d.gif" alt="Turntable of the textured 3D model huragok made from its logo" width="400" />
</p>

That's the logo at the top of this page, run through `huragok create --from .github/huragok.png --providers tripo`. Tripo returned a textured 1.46M-face model in 1m34s for $0.30. [`examples/huragok-logo/huragok.glb`](examples/huragok-logo/huragok.glb) is that model cut to 60k faces (3.5 MB); drag it into [glTF Viewer](https://gltf-viewer.donmccurdy.com/) to look around it.

## Commands

| Command | What it does |
|---|---|
| `huragok create "<prompt>"` | Sends the prompt to every selected model's text-to-3D API in parallel |
| `huragok create --from shot.png` | Sends your PNG or JPEG to every model's image-to-3D API instead |
| `huragok create "<prompt>" --concept` | Generates one concept image from the prompt with OpenAI, then sends that image |
| `huragok view [out-dir]` | Opens every model of a run side by side in the browser, cameras in sync |
| `huragok optimize model.glb --faces 60000 --max-texture 2048` | Makes an existing GLB game-ready |
| `huragok models` | Lists every model, its price, and whether its keys are set |
| `huragok mcp` | Runs a local MCP server over stdin/stdout for AI agents |

Each run writes `<out-dir>/<model>.glb` for every model that succeeds, `run.json` with every model's status, time, cost, triangle count and error, and `index.html` for `huragok view`.

---

## Quick start

### 1. Install

```bash
go install github.com/jorgoose/huragok/cmd/huragok@latest
```

Or download a binary from [Releases](https://github.com/jorgoose/huragok/releases), or build from a clone with `go build ./cmd/huragok/`.

### 2. Set keys

The easiest start is one [fal.ai](https://fal.ai/dashboard/keys) key, which reaches every fal model below. Direct vendor keys are optional and run alongside it.

```bash
export HURAGOK_FAL_KEY="..."              # every fal-* model
export HURAGOK_HUNYUAN_SECRET_ID="..."    # Tencent Cloud SecretId, direct Hunyuan3D
export HURAGOK_HUNYUAN_SECRET_KEY="..."   # Tencent Cloud SecretKey
export HURAGOK_MESHY_KEY="..."            # direct Meshy (needs Meshy Pro or higher)
export HURAGOK_TRIPO_KEY="..."            # direct Tripo
export HURAGOK_RODIN_KEY="..."            # direct Rodin
export HURAGOK_OPENAI_KEY="..."           # only for --concept
```

Get keys: [fal.ai](https://fal.ai/dashboard/keys) · [Tencent Cloud](https://console.tencentcloud.com/cam/capi) · [Meshy](https://www.meshy.ai/api) · [Tripo](https://platform.tripo3d.ai/) · [Rodin](https://hyper3d.ai/api-dashboard) · [OpenAI](https://platform.openai.com/api-keys)

### 3. Run and compare

```bash
huragok create --from concept.png --out-dir crate
huragok view crate
```

All models run at the same time, usually finishing in 1-3 minutes. A line before they start shows the summed fal list price, e.g. `fal list price ≈ $1.98 for 5 model(s)`.

## Use with an AI agent

In Claude Code, register the binary on your `PATH` (v0.3.0 or later):

```bash
claude mcp add huragok -- huragok mcp
```

Start the client with your provider keys in its environment. In other MCP clients, use `huragok` as the command and `["mcp"]` as the arguments.

For clients that install MCP bundles, download `huragok.mcpb` from [Releases](https://github.com/jorgoose/huragok/releases) or look for `io.github.jorgoose/huragok` in the [MCP Registry](https://registry.modelcontextprotocol.io/?search=io.github.jorgoose%2Fhuragok). The bundle uses Node.js 18+ to start the included macOS, Windows or Linux binary (x64 or arm64). Configure provider keys in the client for paid generation. Optimizing an existing GLB needs no key. Use absolute paths for local files and output directories.

`list_models` shows which keys are set without revealing them. `generate_3d` **starts a paid run** and returns a `job_id`. Call `get_run` with that ID and `wait_seconds: 50` until the state changes from `running`. `view_run` opens the comparison page; `optimize_glb` works on any local GLB. Job IDs and viewer URLs last until the server stops. The files and `run.json` stay on disk.

### Claude Code skill

To use the CLI directly from Claude Code, install the [Huragok skill](skills/huragok/SKILL.md) from a clone or an unpacked release containing `skills/huragok/`:

```bash
mkdir -p ~/.claude/skills/huragok
cp skills/huragok/SKILL.md ~/.claude/skills/huragok/
```

Start a new Claude Code session and try `/huragok shrink the textures in model.glb to 1024 pixels`. This runs locally without keys. The skill also covers paid generation and comparing results. It doesn't require the MCP server.

## Models

`huragok models` prints this table with your keys filled in.

**fal.ai** (one `HURAGOK_FAL_KEY`; list prices from fal.ai on 2026-12-18):

| `--providers` name | Model | Text → 3D | Image → 3D | Default |
|---|---|---|---|---|
| `fal-trellis2` | Microsoft TRELLIS.2 (1024p) | n/a | $0.30 | yes |
| `fal-seed3d` | ByteDance Seed3D v3 | n/a | ~$0.50 | yes |
| `fal-tripo` | Tripo H3.1 (text) / H3.5 (image) | $0.20 | $0.40 | yes |
| `fal-rodin` | Rodin Gen-2.5, PBR | $0.40 | $0.40 | yes |
| `fal-hunyuan` | Hunyuan3D 3.1 Pro | $0.375 | $0.375 | yes |
| `fal-meshy` | Meshy 7.5, 2K textures | $1.20 | $1.20 | no |

Any other fal model that takes `image_url` or `prompt` and returns `model_glb` or `model_mesh` runs as `--providers fal:<endpoint>`, for example `fal:tripo3d/h3.1/image-to-3d` or `fal:hunyuan-3d/v3.6/image-to-3d`.

**Direct vendor APIs:**

| `--providers` name | Keys | Prompt limit | Model | Cost per model |
|---|---|---|---|---|
| [`hunyuan`](https://console.tencentcloud.com/cam/capi) | `HURAGOK_HUNYUAN_SECRET_ID` + `HURAGOK_HUNYUAN_SECRET_KEY` | 200 characters | Hunyuan3D Rapid, PBR | not reported by the API |
| [`meshy`](https://www.meshy.ai/api) | `HURAGOK_MESHY_KEY` (Meshy Pro or higher) | 800 characters | `meshy-7.5`, `meshy-7` texture | 30 credits |
| [`tripo`](https://platform.tripo3d.ai/) | `HURAGOK_TRIPO_KEY` | 1024 characters | `v3.1-20260211` | $0.20 text, $0.30 image |
| [`rodin`](https://hyper3d.ai/api-dashboard) | `HURAGOK_RODIN_KEY` | 1024 characters | Gen-2.5-Low, PBR | 0.5 credits |

Without `--providers`, huragok runs every direct vendor whose keys are set, plus, when `HURAGOK_FAL_KEY` is set, the fal models marked "Default" that accept your input: about $1.98 per image or $0.98 per prompt. A fal model from a vendor you already reach with a direct key is skipped, so nothing is paid for twice. `--providers fal-meshy,tripo` runs exactly those.

## Inputs

- **A prompt**: `huragok create "sci-fi cargo crate, metal panels, glowing indicators, game prop"`. TRELLIS.2 and Seed3D only take images; use `--concept` to reach them from text.
- **`--concept`** generates one concept image from the prompt with OpenAI `gpt-image-2.6-flare` (needs `HURAGOK_OPENAI_KEY`), saves it as `<out-dir>/concept.png`, and sends that image instead of the prompt. Rerunning the same prompt into the same directory reuses `concept.png` instead of paying for a new one; delete it to get a fresh image.
- **`--from shot.png`** sends your own PNG or JPEG instead of a prompt (don't pass a prompt with it). The image is copied to `<out-dir>/input.png` (or `input.jpg`).

Every model gets the identical image, so they compare fairly. For fal models the image is uploaded once per run to fal's CDN, where it has a public URL that expires after a day.

## Compare: `huragok view`

`huragok view crate` serves `crate/` on a local port and opens the comparison page: the input, then one card per model with a rotatable 3D view, time, cost, triangles, size and a download link. Dragging one model turns all of them, so you compare the same side of each; uncheck "Sync cameras" to look independently. `--no-open` only prints the URL.

The page is a static `index.html` that reads `run.json`, so a run directory can also be published as is on any static host. Opening it straight from disk doesn't work, because browsers block `file://` pages from loading the models.

## Game-ready output: `--faces` and `--max-texture`

Generators return heavy meshes: Tripo's model of the logo had 1.46M triangles in 47 MB.

```bash
huragok create --from shot.png --faces 60000 --max-texture 2048
huragok optimize tripo.glb --faces 60000 --max-texture 2048   # an existing file → tripo.opt.glb
```

- `--faces N` simplifies each mesh to at most N triangles with [gltfpack](https://github.com/zeux/meshoptimizer) (meshoptimizer), which must be on `PATH`: `npm install -g gltfpack`, or a binary from [meshoptimizer releases](https://github.com/zeux/meshoptimizer/releases). huragok checks for it before any model is paid for. When gltfpack's quality-preserving pass stops above N (Rodin's 500k-triangle model stopped at 69.5k of 60k), huragok reruns it in aggressive mode.
- `--max-texture N` shrinks every texture to at most N pixels per side and re-encodes opaque ones as JPEG; it needs nothing installed.
- The vendor's original is kept as `<model>.source.glb`; `run.json` lists it as `source_file` with its `source_faces`. If optimizing fails, that model is marked failed and the original stays.

On the logo model, `--faces 60000 --max-texture 2048` took 2 seconds and went from 47.3 MB to 3.6 MB.

## Output, reruns and errors

- `--out-dir <dir>` changes where files go (default `huragok-out`). Rerunning the same prompt and image into the same directory merges into its `run.json`: models that succeed replace their earlier result, and a model that fails keeps its earlier one and records the failure as `last_error`. A different prompt or image first deletes the models and image the old `run.json` lists.
- `run.json` has the `prompt` (absent for `--from`), the `image` (`file`, `source` `concept` or `file`, `model` or `path`, `sha256`), and per model `provider`, `model`, `status`, `file`, `faces`, `bytes`, `seconds`, `cost`, `task_id`, `error`, `last_error`, `source_file` and `source_faces`. fal costs are list prices, shown as `~$0.30`.
- `--timeout 15m` changes the per-model time limit (default `10m`).
- If at least one model produces a GLB, huragok exits 0; the failures are listed with the vendor's task ID when the job was submitted. It exits 1 only when every model in the run fails or the setup is wrong. Ctrl-C cancels the running models, still writes `run.json` (status `cancelled`) and exits 130; a second Ctrl-C quits immediately.
- A status line every 30 seconds shows each unfinished model's progress. Rate limits, server errors and network failures while uploading, polling or downloading are retried; job submission is never retried, so a job is never paid for twice.

### Prompt limits and moderation

Keep prompts within the shortest limit of the direct vendors you run: Hunyuan3D accepts 200 characters, Meshy 800, Tripo and Rodin 1024. A vendor whose limit is exceeded fails right away without being called; the others still run. Each vendor applies its own content moderation and may reject a prompt the others accept; huragok doesn't retry a rejected prompt.

Images must be PNG or JPEG. Direct Hunyuan3D needs each side between 128 and 5000 pixels and at most 6 MB once base64-encoded (about 4.5 MB on disk); direct Meshy at most 20 MB and each side at least 32 pixels; direct Tripo at most 20 MB. As with prompts, a vendor whose limits the image breaks fails without being called.

---

## Demo walkthrough

Step-by-step guide for demoing huragok live.

### Before the demo

1. Open a terminal in the huragok project directory
2. Make sure your keys are exported (see Quick start above) and `huragok models` shows them as set
3. Have the [GitHub repo](https://github.com/jorgoose/huragok) open as reference

### Run the demo

**Step 1 — kick off the run.** Type the command and hit enter:

```bash
huragok create "sci-fi sidearm, compact futuristic handgun prop, matte gray with blue energy accents, game asset" --concept --faces 60000 --out-dir demo
```

**Step 2 — talk while the models generate (~1-3 min).** Explain what's happening:
- "huragok just made one concept image and sent it to every 3D model at once: TRELLIS, Seed3D, Tripo, Rodin, Hunyuan3D"
- "Every model gets the identical image, so this is a fair comparison on my own input, not a benchmark someone else ran"
- "Each result gets simplified to 60k triangles, so it's ready for a game engine"
- "It's built to be called by AI coding agents — Claude Code invokes it as a skill to generate game assets on the fly"

**Step 3 — models land.** Each model prints a line as it finishes, with its time and cost.

**Step 4 — compare.** Run `huragok view demo`. Drag one model; every other model turns with it. Point out the triangle counts and costs under each.

### If something goes wrong

- **One model fails** — the others still finish and huragok still exits 0; the error is printed and saved in `run.json`. Rerun just that model with `--providers <name>` and the same `--out-dir`; the other models stay.
- **A vendor rejects the prompt** — that vendor's moderation blocked it or it is over that vendor's length limit. Rephrase or shorten it and run again.
- **A model times out** — run it again, or raise the limit with `--timeout 15m`
- **Billing error** (HTTP 402/403, insufficient balance, `API_INSUFFICIENT_FUNDS`) — add credits on that vendor's or fal's site. Meshy API keys need a Pro plan or higher.

### Alternative demo prompts

```bash
# Cargo crate
"futuristic sci-fi cargo crate, metal panels with glowing blue indicators, weathered surface, game prop"

# Alien artifact
"ancient alien artifact, glowing runes, crystalline structure, mysterious game prop"

# Military container
"military supply container, olive drab, stenciled markings, industrial game prop"

# Sci-fi helmet
"futuristic combat helmet, angular visor, matte black with blue accents, game asset"
```

---

## Where it's headed

The longer-term design (prompt refinement, a review UI, run management, headless agent mode) is in [docs/vision.md](docs/vision.md), and the architecture is in [PLAN.md](PLAN.md). None of that is built yet.
