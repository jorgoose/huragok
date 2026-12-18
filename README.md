<p align="center">
  <img src=".github/huragok.png" alt="huragok logo" width="280" />
</p>

<h1 align="center">huragok</h1>

<p align="center">
  Describe what you want. Get a 3D model back.<br><br>
  <code>huragok create "sci-fi cargo crate, metal panels, glowing indicators"</code>
</p>

huragok is a CLI tool that turns a text description into textured 3D models in a few minutes. It sends your prompt to several text-to-3D vendors at once (Tencent Hunyuan3D, Meshy, Tripo and Rodin), calling each vendor's own API directly, and writes one .glb per vendor that you can drop into any game engine or 3D viewer.

No modeling skills required. No manual steps. One command, one model per vendor to compare.

Named after the <a href="https://www.halopedia.org/Huragok">Huragok</a> (Engineers) from Halo — creatures that fabricate complex objects out of thin air.

## The logo, in 3D

<p align="center">
  <img src=".github/huragok-3d.gif" alt="Turntable of the textured 3D model huragok made from its logo" width="400" />
</p>

That's the logo at the top of this page, run through `huragok create --from .github/huragok.png --providers tripo`. Tripo returned a textured 1.46M-face model in 1m34s for $0.30. [`examples/huragok-logo/huragok.glb`](examples/huragok-logo/huragok.glb) is that model decimated to 60k faces in Blender (3.5 MB); drag it into [glTF Viewer](https://gltf-viewer.donmccurdy.com/) to look around it.

## Status

huragok has one command today: `huragok create "<prompt>" [--concept] [--providers <list>] [--out-dir <dir>] [--timeout <duration>]`, or `huragok create --from <image>` in place of the prompt. It sends the prompt to every selected vendor's text-to-3D API in parallel, or one image to every vendor's image-to-3D API, and writes `<out-dir>/<vendor>.glb` for each vendor that succeeds, plus `<out-dir>/run.json` with every vendor's status, time, reported cost and error. It ships with a [Claude Code skill file](skills/huragok.md) for that command.

| Vendor | `--providers` name | Keys | Prompt limit | Default model | Cost per model |
|---|---|---|---|---|---|
| Tencent Hunyuan3D Rapid | `hunyuan` | `HURAGOK_HUNYUAN_SECRET_ID` + `HURAGOK_HUNYUAN_SECRET_KEY` | 200 characters | Rapid, PBR | not reported by the API |
| Meshy | `meshy` | `HURAGOK_MESHY_KEY` (needs Meshy Pro or higher) | 800 characters | `meshy-7.5`, `meshy-7` texture | 30 credits |
| Tripo | `tripo` | `HURAGOK_TRIPO_KEY` | 1024 characters | `v3.1-20260211` | $0.20 |
| Rodin (Hyper3D) | `rodin` | `HURAGOK_RODIN_KEY` | 1024 characters | Gen-2.5-Low, PBR | 0.5 credits |

Everything under [Planned design](#planned-design-not-built-yet) below describes where huragok is headed and isn't built yet: prompt refinement, post-processing, the review UI, run management, `--auto`/`--json`, other providers and the rest of the CLI reference. The full spec is in [PLAN.md](PLAN.md).

---

## Quick start

### 1. Set environment variables

Every vendor is optional. Set the keys for the vendors you have accounts with; huragok runs all of them by default.

```bash
export HURAGOK_HUNYUAN_SECRET_ID="..."   # Tencent Cloud SecretId
export HURAGOK_HUNYUAN_SECRET_KEY="..."  # Tencent Cloud SecretKey
export HURAGOK_MESHY_KEY="..."
export HURAGOK_TRIPO_KEY="..."
export HURAGOK_RODIN_KEY="..."
export HURAGOK_OPENAI_KEY="..."          # only for --concept
```

### 2. Build

```bash
go build ./cmd/huragok/
```

### 3. Run

```bash
./huragok create "futuristic sci-fi cargo crate, metal panels with glowing blue indicators, game prop"
```

All vendors run at the same time, usually finishing in 1-3 minutes. Models land in `huragok-out/` as `hunyuan.glb`, `meshy.glb`, `tripo.glb` and `rodin.glb`, next to `run.json`.

Flags:

- `--providers meshy,tripo` runs only those vendors (each must have its keys set). Default: every vendor with keys set.
- `--out-dir <dir>` changes where the files go (default `huragok-out`). Rerunning the same prompt into the same directory merges into its `run.json`: vendors that succeed replace their earlier model, and a vendor that fails keeps its earlier model and records the failure as `last_error`.
- `--timeout 15m` changes the per-vendor time limit (default `10m`).
- `--concept` first generates one concept image from the prompt with OpenAI `gpt-image-2.6-flare` (needs `HURAGOK_OPENAI_KEY`), saves it as `<out-dir>/concept.png`, and sends that image instead of the prompt to every vendor. Rerunning the same prompt into the same directory reuses `concept.png` instead of paying for a new one; delete it to get a fresh image.
- `--from shot.png` sends your own PNG or JPEG to every vendor instead of a prompt (don't pass a prompt with it). The image is copied to `<out-dir>/input.png` (or `input.jpg`).

Every vendor gets the identical image, so the models compare fairly. `run.json` records it under `image` (`file`, `source` `concept` or `file`, `model` or `path`, `sha256`). A different prompt or image first deletes the models and image the old `run.json` lists.

If at least one vendor produces a model, huragok exits 0; vendors that failed are listed in the output and in `run.json`, with the vendor's task ID when the job was submitted. It exits 1 only when every vendor in this run fails or the setup is wrong (no keys, unknown vendor name). Ctrl-C cancels the running vendors, still writes `run.json` (status `cancelled`) and exits 130; a second Ctrl-C quits immediately.

While vendors run, a status line every 30 seconds shows each unfinished vendor's progress. Rate limits, server errors and network failures while polling or downloading are retried; job submission is never retried, so a job is never paid for twice.

### Prompt limits and moderation

Keep prompts within the shortest limit of the vendors you run: Hunyuan3D accepts 200 characters, Meshy 800, Tripo and Rodin 1024. A vendor whose limit is exceeded fails right away without being called; the others still run. Each vendor applies its own content moderation and may reject a prompt the others accept; huragok doesn't retry a rejected prompt.

Images must be PNG or JPEG. Hunyuan3D needs each side between 128 and 5000 pixels and at most 6 MB once base64-encoded (about 4.5 MB on disk); Meshy at most 20 MB and each side at least 32 pixels; Tripo at most 20 MB. As with prompts, a vendor whose limits the image breaks fails without being called.

---

## Demo walkthrough

Step-by-step guide for demoing huragok live.

### Before the demo

1. Open a terminal in the huragok project directory
2. Make sure env vars are exported (see Quick start above)
3. Have a browser tab open with [glTF Viewer](https://gltf-viewer.donmccurdy.com/) for showing results
4. Have a browser tab open with the [GitHub repo](https://github.com/jorgoose/huragok) as reference

### Run the demo

**Step 1 — kick off the pipeline.** Type the command and hit enter:

```bash
./huragok create "sci-fi sidearm, compact futuristic handgun prop, matte gray with blue energy accents, game asset" --out-dir demo
```

The audience sees:
```
  ● HURAGOK — 3D Asset Pipeline

  Prompt:  sci-fi sidearm, compact futuristic handgun prop...

  ▸ Generating with hunyuan, meshy, tripo, rodin (in parallel)
```

**Step 2 — talk while the vendors generate (~1-3 min).** Explain what's happening:
- "This is huragok — a Go CLI that wraps text-to-3D generation into one command"
- "The prompt just went to four 3D vendors at once — Tencent Hunyuan3D, Meshy, Tripo and Rodin — straight to each vendor's own API"
- "Each one returns a textured mesh, so we get four takes on the same prop to pick from"
- "The tool is designed to be called by AI coding agents — Claude Code can invoke it as a skill to generate game assets on the fly"
- "Built in Go for instant startup and single-binary distribution"

**Step 3 — models land.** Each vendor prints a line as it finishes:
```
  ✓ tripo  demo/tripo.glb (6.8 MB, 48.2s, $0.20)
  ✓ hunyuan  demo/hunyuan.glb (10.3 MB, 1m5s)
  ✓ rodin  demo/rodin.glb (4.1 MB, 1m21s, 0.5 credits)
  ✓ meshy  demo/meshy.glb (12.6 MB, 2m3s, 30 credits)

  ✓ 4/4 models → /home/you/huragok/demo
```

**Step 4 — show the results.** Drag the `.glb` files from `demo/` into the glTF Viewer browser tab one at a time. Rotate each model, zoom in, compare the textures. `demo/run.json` has every vendor's time and cost.

### If something goes wrong

- **One vendor fails** — the others still finish and huragok still exits 0; the error is printed and saved in `run.json`. Rerun just that vendor with `--providers <vendor>` and the same `--out-dir`; the other models stay.
- **A vendor rejects the prompt** — that vendor's moderation blocked it or it is over that vendor's length limit (Hunyuan3D 200 characters, Meshy 800, Tripo/Rodin 1024). Rephrase or shorten it and run again.
- **A vendor times out** — run it again, or raise the limit with `--timeout 15m`
- **Billing error** (HTTP 402, insufficient balance, `API_INSUFFICIENT_FUNDS`) — add credits on that vendor's site. Meshy API keys need a Pro plan or higher.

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

# Planned design (not built yet)

The sections below describe the full design from [PLAN.md](PLAN.md). Only `huragok create` with `--providers`, `--out-dir`, `--timeout`, `--concept` and a single-image `--from` exists today; see [Status](#status).

## Usage scenarios

### "I need a gun model for my game"

You're building an FPS and need a rifle model. You don't have a 3D artist.

```bash
$ huragok create "futuristic assault rifle, angular design, matte black with blue accents"
```

huragok refines your prompt, shows you what it came up with — you approve it. It generates concept art — a clean side-view of the rifle. Looks good, you accept. It sends that to Hunyuan3D, waits about a minute, and drops a 48k-face mesh on disk. You inspect it in the review UI (`huragok review`), approve, and it decimates it down to 8k faces and writes `static/assault_rifle.glb`. Total time: ~2 minutes. Cost: ~$0.15.

### "Claude, add a new prop to the arena"

You're working in Claude Code on your game project. You tell Claude you want a new asset. Claude knows about the `huragok` skill, so it runs:

```bash
huragok create "alien energy blade, glowing plasma edge, ornate hilt, fantasy game prop" \
  --output static/energy_blade.glb
```

Claude waits for the pipeline to complete (~2 minutes), confirms the .glb was generated, then wires it into the game code — imports the GLB, adds it to the scene, and sets up the logic. You never left your editor.

`huragok` ships with a [Claude Code skill file](skills/huragok.md) that teaches Claude when and how to invoke the CLI, including prompt guidelines and content filter workarounds. Copy it to your project's `.claude/skills/` directory to enable this workflow.

### "The crate model looks bad, I want to try a different provider"

You generated a cargo crate last week. The shape was fine but the textures were muddy. Your concept art was great though — you don't want to redo that.

```bash
$ huragok runs
  2026-03-10_cargo_crate_a3f8   complete   hunyuan3d/pro   $0.14
  2026-03-12_plasma_rifle_b7c2  complete   hunyuan3d/pro   $0.16

$ huragok resume 2026-03-10_cargo_crate_a3f8 --from model3d --provider meshy
```

It picks up the existing concept art, sends it to Meshy instead of Hunyuan, and runs post-processing on the new mesh. The concept art wasn't regenerated, so you only paid for one 3D generation call. At scale, this kind of selective re-run adds up — skipping redundant stages across dozens of assets can significantly reduce API costs.

### "I have sketches from my artist, turn them into models"

Your concept artist drew reference sheets for five weapons. You want 3D models from those drawings.

```bash
$ huragok create --from ./sketches/shotgun_front.png ./sketches/shotgun_side.png \
    --output static/shotgun.glb
```

Skips prompt refinement and image generation entirely. Goes straight from your artist's images into 3D generation.

### "I need to batch-generate props for a whole level"

You have a list of environment props you need. You write a simple script:

```bash
#!/bin/bash
assets=(
  "metal storage locker, military, dented:storage_locker"
  "wall-mounted terminal screen, sci-fi:wall_terminal"
  "fluorescent ceiling light panel, industrial:ceiling_light"
  "fire extinguisher, futuristic design:extinguisher"
)

for entry in "${assets[@]}"; do
  prompt="${entry%%:*}"
  name="${entry##*:}"
  huragok create "$prompt" --auto --output "static/${name}.glb" --json
done
```

Runs headlessly, generates all four assets unattended. Check the results in the review UI afterward.

### "I want to review everything from today's generation session"

You generated a handful of assets throughout the day. You want to review them all, compare variants, and decide which to keep.

```bash
$ huragok review
```

Opens a local web dashboard in your browser. You see all today's runs, can rotate and inspect each 3D model, compare side-by-side, view the concept art that produced each one, and check costs.

---

## Review UI

The terminal is fine for approving prompts and kicking off generation, but reviewing images and 3D models requires actual visual inspection. huragok includes an optional local web dashboard for this.

```bash
# Open the review UI for all runs
huragok review

# Open a specific run
huragok review 2026-03-10_cargo_crate_a3f8
```

This launches a lightweight local server and opens your browser. No Electron, no install — just a local page.

### What you can do in the review UI

**Run timeline** — browse all past runs chronologically, filter by status, search by prompt.

**Image gallery** — view generated concept art at full resolution. Compare multiple generations side by side. Zoom, pan, check details.

**3D model viewer** — interactive three.js viewer for inspecting meshes. Rotate, zoom, check from all angles. Toggle wireframe to inspect topology. Switch between raw and post-processed versions.

**Before/after comparison** — side-by-side view of the raw mesh vs. the post-processed output. See poly count reduction, texture changes, scale normalization.

**Variant picker** — when you generate multiple variants at the 3D stage, view them all in a carousel and pick the winner.

**Cost dashboard** — running total of API spend, broken down by provider and stage. Useful for tracking budget over time.

The review UI reads directly from the `.huragok/runs/` directory. It doesn't store anything extra — if you delete a run from disk, it disappears from the UI.

---

## Pipeline overview

```
  "sci-fi cargo crate"
         │
         ▼
  ┌─────────────┐     ┌─────────────┐     ┌─────────────┐     ┌─────────────┐
  │   PROMPT     │     │   IMAGE      │     │   MODEL      │     │    POST      │
  │   refine     │────▶│   generate   │────▶│   generate   │────▶│   process    │
  │              │     │              │     │              │     │              │
  └──────┬───────┘     └──────┬───────┘     └──────┬───────┘     └──────┬───────┘
         │                    │                    │                    │
     checkpoint           checkpoint           checkpoint           output
     (review)             (review)             (review)               │
                                                                      ▼
                                                              cargo_crate.glb
                                                               (game-ready)
```

Every stage produces artifacts, pauses for review, and only advances when approved. Any stage can be skipped, re-run, or swapped to a different provider. The entire run is saved to disk so you can resume, branch, or reproduce it later.

---

## Workflow modes

huragok supports three primary workflows depending on how much control you want over the output.

### Full pipeline (maximum control)

```bash
huragok create "plasma rifle" --pipeline full
```

```
text prompt → refined prompt → concept image(s) → 3D model → post-processed .glb
```

Best when you want to see and approve the concept art before committing to 3D generation. Useful for hero assets where visual fidelity matters.

### Direct (fast iteration)

```bash
huragok create "plasma rifle" --pipeline direct
```

```
text prompt → refined prompt → 3D model → post-processed .glb
```

Skips image generation entirely. Sends the refined prompt straight to a text-to-3D provider. Faster and cheaper, but less control over the aesthetic.

### From image (bring your own reference)

```bash
huragok create --from ./concept_art.png
huragok create --from ./front.png ./side.png ./back.png
```

```
your image(s) → 3D model → post-processed .glb
```

Skips prompt and image generation. Useful when you already have concept art, screenshots, or hand-drawn sketches you want to turn into models.

### Headless / agent mode

```bash
huragok create "cargo crate" --auto --output static/cargo_crate.glb --json
```

No interactive checkpoints. Accepts defaults at every stage. Returns structured JSON output. Designed for Claude Code, CI pipelines, or any programmatic caller.

---

## Pipeline stages

### Stage 1: Prompt refinement

**Input:** raw text description from the user
**Output:** an optimized, detailed prompt tuned for the downstream generation model

A terse input like `"sci-fi crate"` doesn't produce great results from image or 3D generators. This stage expands it into a detailed description with material callouts, lighting guidance, stylistic direction, and structural details.

```
╭─ Prompt Refinement ─────────────────────────────────────╮
│                                                          │
│  Input:   "sci-fi cargo crate"                           │
│                                                          │
│  Refined: "A weathered military cargo crate with brushed │
│  titanium panels, recessed glowing blue status           │
│  indicators along the top edge, angular hard-surface     │
│  sci-fi design, scratched and dented surface detail,     │
│  reinforced corner brackets, isolated on a neutral       │
│  background, suitable for PBR 3D model reference"        │
│                                                          │
│  [a]ccept  [e]dit  [r]egenerate  [s]kip stage            │
╰──────────────────────────────────────────────────────────╯
```

The refinement is provider-aware. If the next stage is image generation, the prompt is tuned for that (emphasizing visual description, "isolated on neutral background", etc). If going direct to 3D, the prompt is tuned differently (emphasizing geometry, topology hints, material properties).

**Provider options:** OpenAI, Anthropic, or any LLM API.

### Stage 2: Image generation

**Input:** refined prompt
**Output:** one or more concept images

This stage is **skipped entirely** in `--pipeline direct` mode.

```
╭─ Image Generation ──────────────────────────────────────╮
│                                                          │
│  Provider: openai (gpt-image-1)                          │
│  Mode:     single | multi-angle | sheet                  │
│                                                          │
│  Generated 1 image:                                      │
│    → .huragok/runs/run_03/images/concept_001.png         │
│                                                          │
│  [a]ccept  [r]egenerate  [v]iew                          │
│  [+] generate additional angles from this concept        │
│  [m]anual — provide your own image instead                │
│  [s]wap provider                                         │
╰──────────────────────────────────────────────────────────╯
```

**Image modes:**

- **`single`** — one hero concept image. The 3D provider handles multi-view reconstruction internally. Good default.
- **`multi-angle`** — generates a front view, then uses a multi-view synthesis model (e.g., Zero123++, SV3D, or the 3D provider's own multi-view mode) to produce consistent side/back/3-quarter views from the hero image. Gives the 3D stage more information to work with.
- **`sheet`** — generates a single turnaround/model-sheet style image with multiple angles composed into one frame. Some 3D providers handle these well.

An important nuance: generating separate images from separate prompts produces inconsistent results (four different-looking crates). True multi-angle requires either:
1. Generating one hero image, then using a model with strong editing capabilities (e.g., OpenAI's GPT-image-1, Nana Banana Pro) to produce consistent rotated views of the same object — these models can take the original image as a reference and re-render it from a different angle while preserving identity
2. Using a dedicated multi-view synthesis model (e.g., Zero123++, SV3D) to derive views from the hero image
3. Generating a turnaround sheet in a single image

huragok handles this automatically based on the selected mode and available providers.

**Provider options:** OpenAI (gpt-image-2.6-flare), Stability AI, or manual upload.

### Stage 3: 3D model generation

**Input:** text prompt (direct mode) or image(s) (full/from-image mode)
**Output:** raw 3D mesh

The core of the pipeline. Calls a text-to-3D or image-to-3D API and returns a mesh.

```
╭─ 3D Generation ─────────────────────────────────────────╮
│                                                          │
│  Provider:  hunyuan3d (pro)                              │
│  Input:     1 concept image (single mode)                │
│                                                          │
│  Status:    Generating... ████████████░░░░ 74%           │
│  Elapsed:   38s                                          │
│                                                          │
│  Result:    .huragok/runs/run_03/model_raw.glb           │
│  Faces:     48,200  |  Vertices: 24,800                  │
│                                                          │
│  [a]ccept  [r]egenerate  [v]iew (open 3D viewer)         │
│  [1-3] generate variants and pick best                   │
│  [b]ack — return to image stage with different concept    │
│  [s]wap provider                                         │
╰──────────────────────────────────────────────────────────╯
```

**Variant generation:** Option `[1-3]` generates multiple meshes from the same input and lets you compare. Costs more API calls but useful for important assets.

**Provider options:** Tencent Hunyuan3D (Pro/Rapid), Meshy, Tripo, Rodin, or any provider that exposes a REST API.

### Stage 4: Post-processing

**Input:** raw mesh from stage 3
**Output:** optimized, game-ready .glb

Raw meshes from generative models are rarely game-ready. They tend to have too many polygons, baked-in lighting in textures, inconsistent scale, and no PBR material separation. This stage cleans them up.

```
╭─ Post-Processing ───────────────────────────────────────╮
│                                                          │
│  Operations:                                             │
│    ✓ Poly reduction   48,200 → 8,000 faces (-83%)       │
│    ✓ Texture bake     PBR 2048x2048                      │
│    ✓ Normal map       generated from high-poly           │
│    ✓ Scale normalize  fitted to 1x1x1 unit bounds        │
│    ✓ Mesh cleanup     removed 12 floating vertices       │
│                                                          │
│  Output: .huragok/runs/run_03/model_final.glb  (2.1 MB) │
│                                                          │
│  [a]ccept  [r]edo with different settings                 │
│  [e]xport to additional formats                          │
╰──────────────────────────────────────────────────────────╯
```

**Operations (all configurable, all optional):**

| Operation | What it does | Default |
|---|---|---|
| Poly reduction | Decimates mesh to target face count | 8,000 faces |
| Texture bake | Bakes PBR maps (albedo, normal, roughness, metallic) | 2048x2048 |
| Scale normalize | Fits model to a unit bounding box | enabled |
| Mesh cleanup | Removes degenerate tris, isolated vertices, fixes normals | enabled |
| Format conversion | Converts to target format(s) | .glb |

**Tooling:** Uses [gltf-transform](https://gltf-transform.dev/) for GLB processing and optimization. Optionally uses Blender headless for operations that need it (complex decimation, UV unwrapping, format export beyond glTF).

---

## Provider configuration

huragok is model-agnostic. Each pipeline stage has a provider that can be swapped independently.

### Configuration hierarchy

Settings are resolved in this order (later wins):

1. **Built-in defaults** — sensible starting points
2. **Global config** — `~/.huragok/config.toml` — your API keys and personal defaults
3. **Project config** — `.huragok/config.toml` — project-specific style, targets, providers
4. **CLI flags** — per-invocation overrides

### Example configuration

```toml
# .huragok/config.toml

[prompt]
provider = "openai"           # LLM for prompt refinement
model = "gpt-4o"
# Optional: style direction injected into every refinement
style_prefix = "Halo-inspired sci-fi military aesthetic"

[image]
provider = "openai"
model = "gpt-image-1"
mode = "single"               # single | multi-angle | sheet
size = "1024x1024"

[model3d]
provider = "hunyuan3d"        # hunyuan3d | meshy | tripo | rodin
edition = "pro"               # pro | rapid (provider-specific)

[postprocess]
enabled = true
target_faces = 8000
texture_size = 2048
normalize_scale = true
cleanup = true
format = "glb"                # glb | gltf | fbx | obj

[postprocess.blender]
enabled = false               # enable for advanced operations
path = "blender"              # path to Blender binary
```

### API keys

Stored in the global config or as environment variables:

```bash
export HURAGOK_OPENAI_KEY="sk-..."
export HURAGOK_HUNYUAN_SECRET_ID="..."
export HURAGOK_HUNYUAN_SECRET_KEY="..."
```

---

## Run management

Every invocation of `huragok create` produces a **run** — a directory containing all intermediate artifacts, settings, and metadata.

### Run directory structure

```
.huragok/runs/
└── 2026-03-16_cargo_crate_a3f8/
    ├── meta.json               # run ID, timestamps, provider settings, costs
    ├── prompt_input.txt        # original user prompt
    ├── prompt_refined.txt      # refined prompt from stage 1
    ├── images/                 # concept images from stage 2
    │   ├── concept_001.png
    │   └── concept_002.png
    ├── model_raw.glb           # raw output from stage 3
    ├── model_final.glb         # post-processed output from stage 4
    └── logs.txt                # provider responses, timing, errors
```

### Run commands

```bash
# List all runs
huragok runs

# Inspect a specific run
huragok runs inspect <run-id>

# Resume a run from a specific stage
huragok resume <run-id> --from image

# Re-run from a stage with different settings
huragok resume <run-id> --from model3d --provider meshy

# Delete old runs
huragok runs clean --older-than 30d
```

### Resuming

Resuming is a first-class concept. API calls cost money and time — if 3D generation produces a bad mesh, you shouldn't have to regenerate the concept art too. `huragok resume` picks up from any stage using the artifacts already on disk.

```bash
# The 3D model was bad, but the concept art was great.
# Re-run just the 3D stage with a different provider:
huragok resume 2026-03-16_cargo_crate_a3f8 --from model3d --provider meshy
```

---

## Agent and automation integration

huragok is designed to be called by AI coding agents (like Claude Code) and CI pipelines, not just humans at a terminal.

### Headless mode

```bash
huragok create "cargo crate, sci-fi military" \
  --auto \
  --output static/cargo_crate.glb \
  --json
```

- **`--auto`** — skips all interactive checkpoints, accepts defaults at every stage
- **`--output`** — copies the final artifact to a specific path (in addition to the run directory)
- **`--json`** — prints structured JSON to stdout when done:

```json
{
  "run_id": "2026-03-16_cargo_crate_a3f8",
  "status": "complete",
  "stages": {
    "prompt": { "status": "complete", "refined_prompt": "..." },
    "image": { "status": "complete", "images": ["...path..."] },
    "model3d": { "status": "complete", "faces": 48200, "vertices": 24800 },
    "postprocess": { "status": "complete", "faces": 8000, "output_size_mb": 2.1 }
  },
  "output": "static/cargo_crate.glb",
  "elapsed_seconds": 94,
  "cost_estimate_usd": 0.18
}
```

### Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Stage failed (check `--json` output for which stage) |
| 2 | Configuration error (missing API key, bad config) |
| 3 | Network/API error (timeout, rate limit) after retries |
| 4 | User cancelled (interactive mode) |

### Claude Code skill integration

huragok is designed to be exposed to Claude Code as a skill. A skill file (`.claude/skills/huragok.md`) teaches the agent when and how to invoke the CLI:

```markdown
# huragok — 3D asset generation

## When to use
When the user asks to create, replace, regenerate, or update a 3D model (.glb),
texture, or visual asset for the project.

## How to use
Run via Bash in headless mode:

  huragok create "<description>" --auto --output <path> --json

Parse the JSON output to confirm success and report the result to the user.
If generation fails, check the run logs and suggest adjustments.

## Examples
- "make me an energy sword model" →
  huragok create "Halo energy sword, glowing plasma blade" --auto --output static/energy_sword.glb --json
- "replace the cargo crate with something more weathered" →
  huragok create "heavily weathered military cargo crate, dented panels, rust" --auto --output static/cargo_box.glb --json
```

### Cost awareness

3D generation APIs are not free. huragok tracks estimated costs per run and can enforce budgets:

```bash
# Set a per-run cost ceiling
huragok create "plasma rifle" --max-cost 0.50

# Show cost summary for recent runs
huragok runs costs --last 30d
```

In `--auto` mode, hitting the cost ceiling causes a non-zero exit rather than silently spending more.

---

## CLI reference

```
huragok create <prompt>          Create a new 3D asset from a text description
  --pipeline <full|direct>       Pipeline mode (default: full)
  --from <path> [path...]        Start from existing image(s), skip prompt/image stages
  --output <path>                Copy final output to this path
  --auto                         Non-interactive, accept all defaults
  --json                         Print structured JSON result to stdout
  --provider <name>              Override 3D generation provider for this run
  --max-cost <usd>               Abort if estimated cost exceeds this amount
  --variants <n>                 Generate n variants at the 3D stage, pick best

huragok resume <run-id>          Resume a previous run
  --from <stage>                 Stage to resume from (prompt|image|model3d|postprocess)
  --provider <name>              Override provider for resumed stages

huragok runs                     List all runs
huragok runs inspect <run-id>    Show details and artifacts for a run
huragok runs costs [--last <d>]  Show cost summary
huragok runs clean               Delete old run artifacts
  --older-than <duration>        e.g. 30d, 7d
  --keep-final                   Keep only final .glb, delete intermediates

huragok config                   Show resolved configuration
huragok config init              Create a .huragok/config.toml in the current project
huragok config set <key> <val>   Set a configuration value

huragok review [run-id]          Open the review UI in your browser
  --port <port>                  Local server port (default: 4680)

huragok providers                List available providers and their capabilities
```

---

## Roadmap

- [x] Core CLI scaffold
- [ ] Configuration system
- [ ] Prompt refinement stage (OpenAI)
- [x] Image generation stage (OpenAI)
- [x] 3D generation stage (Hunyuan3D via Tencent API)
- [ ] Post-processing stage (gltf-transform)
- [ ] Run management (save, list, resume)
- [ ] Headless/JSON mode for agent integration
- [x] Claude Code skill file
- [ ] Cost tracking and budgets
- [ ] Review UI (local web dashboard with 3D viewer)
- [ ] Additional providers (Meshy, Tripo, Stability AI)
- [ ] Turnaround sheet / multi-view synthesis support
- [ ] Recipe/preset system for common asset types
- [ ] Batch generation mode
