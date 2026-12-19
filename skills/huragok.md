# huragok — 3D Asset Generation

Generate 3D models (.glb) from text descriptions or images with many 3D models at once, compare them, and make the chosen one game-ready, using the huragok CLI.

## When to use

Use this skill when the user asks to:
- Create, generate, or make a 3D model or game asset
- Replace or regenerate an existing 3D model
- Turn a description or an image (concept art, a screenshot, a sketch) into a .glb file
- Make an existing .glb lighter or game-ready (fewer triangles, smaller textures)

## Prerequisites

Run `huragok models` first: it lists every model, whether it takes text and/or images, its price, and whether its keys are set.

- **fal.ai** (`HURAGOK_FAL_KEY`) reaches `fal-trellis2`, `fal-seed3d`, `fal-tripo`, `fal-rodin`, `fal-hunyuan` and `fal-meshy`, plus any fal endpoint as `fal:<endpoint>`.
- **Direct vendors**: `hunyuan` (`HURAGOK_HUNYUAN_SECRET_ID` and `HURAGOK_HUNYUAN_SECRET_KEY`), `meshy` (`HURAGOK_MESHY_KEY`, Meshy Pro or higher), `tripo` (`HURAGOK_TRIPO_KEY`), `rodin` (`HURAGOK_RODIN_KEY`).
- `--concept` also needs `HURAGOK_OPENAI_KEY`; `--faces` needs `gltfpack` on PATH (`npm install -g gltfpack`).

If no keys are set, huragok exits with an error listing them; tell the user which keys to set. Each run costs money: tell the user the estimate huragok prints (`fal list price ≈ $X`) when it is more than a couple of dollars.

## Usage

```bash
huragok create "<prompt>" [--concept] [--providers fal-tripo,rodin] [--faces 60000] [--max-texture 2048] [--out-dir <dir>] [--timeout 10m]
huragok create --from <image.png|image.jpg> [same flags]
huragok view <out-dir>                      # compare the results in the browser (for the user; it blocks until Ctrl-C)
huragok optimize <in.glb> --faces 60000 --max-texture 2048 [-o out.glb]
```

One prompt goes to every selected model's text-to-3D API in parallel; with `--concept` or `--from`, one image goes to every model's image-to-3D API instead. Takes ~1-3 minutes total.

- `--providers`: comma-separated models (names from `huragok models`, or `fal:<endpoint>`). Default: every direct vendor with keys, plus the default fal lineup (about $1.98 per image, $0.98 per prompt) when `HURAGOK_FAL_KEY` is set, skipping fal models of vendors reached directly. To save money, pick one or two models.
- `--concept`: generate one concept image from the prompt with OpenAI, save it as `concept.png`, and send it instead of the prompt. Use it to reach image-only models (`fal-trellis2`, `fal-seed3d`) from a description. Rerunning the same prompt into the same `--out-dir` reuses `concept.png`. If OpenAI rejects the prompt (`moderation_blocked`), rephrase it.
- `--from`: send the user's PNG or JPEG instead of a prompt; don't pass a prompt with it, and don't combine it with `--concept`. Saved as `input.png`/`input.jpg`.
- `--faces N` / `--max-texture N`: make each model game-ready (fewer triangles, smaller textures). For game props use `--faces 60000 --max-texture 2048`; for mobile or web, `--faces 20000 --max-texture 1024`. The vendor's original is kept as `<model>.source.glb`.
- `--out-dir`: where the files go (default `huragok-out`). Use one directory per asset. Rerunning the same prompt and image there merges: models that succeed replace their result, models that fail keep their earlier one. A different prompt or image deletes the old models first.
- `--timeout`: per-model time limit (default `10m`).

## Writing prompts

The prompt is sent as-is. Describe one object: shape, materials, colors, style, and "game prop" or "game asset".

**Length limits (direct vendors):** Hunyuan3D 200 characters, Meshy 800, Tripo and Rodin 1024. Keep prompts under 200 characters when running everything; a vendor whose limit is exceeded fails without being called.

**Moderation:** each vendor runs its own content moderation and may reject a prompt the others accept. Weapon words are the most likely to be rejected; prefer terms like sidearm, blaster prop, energy device, handheld prop, game asset.

Good prompt examples:
- `"sci-fi sidearm, compact futuristic handgun prop, sleek angular design, matte gray with blue energy accents, game asset"`
- `"futuristic sci-fi cargo crate, metal panels with glowing blue indicators, weathered surface, game prop"`
- `"alien energy blade, glowing plasma edge, ornate hilt, fantasy game prop"`
- `"military supply container, olive drab, stenciled markings, industrial game prop"`

## Artifacts

In `--out-dir`:
- `<model>.glb`: one per model that succeeded (`tripo.glb`, `fal-trellis2.glb`, `fal_tripo3d_h3.1_image-to-3d.glb` for `fal:` names), optimized when `--faces`/`--max-texture` were given
- `<model>.source.glb`: the vendor's original, when optimized
- `concept.png` or `input.png`/`input.jpg`: the image every model received, for `--concept` and `--from` runs
- `index.html`: the comparison page `huragok view` serves
- `run.json`: the prompt (absent for `--from`), `image` (`file`, `source`, `model` or `path`, `sha256`), `created_at`, `updated_at`, and per model `provider`, `model`, `status` (`ok`, `failed` or `cancelled`), `file`, `faces` (triangles), `bytes`, `seconds`, `cost` (fal list prices appear as `~$0.30`), `task_id`, `error`, `last_error`, `source_file`, `source_faces`

## Error handling

huragok exits 0 if at least one model in this run produced a GLB, 1 if every model failed or the setup is wrong, and 130 if interrupted. Always read `run.json` to see which models failed and why. Transient errors (rate limits, 5xx, network) are retried automatically; paid submissions never are.

- **One model failed** → use the models that succeeded, or rerun just that one with `--providers <name>` and the same `--out-dir`
- **`needs an image; use --from or --concept`** → that model is image-only; add `--concept` or pick another model
- **Prompt too long** (`accepts at most N`) → shorten the prompt, or drop that vendor with `--providers`
- **Moderation rejection** (e.g. Meshy HTTP 403, fal `content_policy_violation`) → rephrase with the safer terms above and run again
- **Billing/credit error** (HTTP 402/403, `insufficient balance`, `API_INSUFFICIENT_FUNDS`, `API_SUBSCRIPTION_PLAN_TOO_LOW`) → tell the user to add credits with that vendor or on fal.ai
- **`--faces needs gltfpack on PATH`** → install it (`npm install -g gltfpack`) or drop `--faces`; `--max-texture` works without it
- **Optimizing failed** → the original is in `<model>.source.glb`; tell the user and use it as is
- **Timed out** → run again, or raise `--timeout`

## Example

User: "Make me a sci-fi crate model for the game"

```bash
huragok create "futuristic sci-fi cargo crate, metal panels with glowing blue indicators, weathered surface, game prop" \
  --concept --faces 60000 --max-texture 2048 --out-dir static/cargo_crate
```

Then verify the output:
```bash
jq '.results[] | {provider, status, faces, cost, error}' static/cargo_crate/run.json
# Each successful model should start with "glTF"
head -c 4 static/cargo_crate/fal-trellis2.glb
```

Tell the user which models succeeded with their triangle counts and costs, suggest `huragok view static/cargo_crate` to compare them, and let them pick which model to keep.
