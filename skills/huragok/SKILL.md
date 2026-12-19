---
name: huragok
description: Generate 3D game assets from a prompt or reference image, compare multiple providers side by side, or reduce triangle counts and texture sizes in an existing GLB. Use for text-to-3D, image-to-3D, and GLB optimization.
license: MIT
---

# huragok — 3D Asset Generation

Generate and compare GLBs from one prompt or image, then reduce triangle counts and texture sizes locally. Check scale and appearance in the target engine before calling an asset ready.

## When to use

Use this skill when the user asks to:
- Create, generate, or make a 3D model or game asset
- Replace or regenerate an existing 3D model
- Turn a description or an image (concept art, a screenshot, a sketch) into a .glb file
- Make an existing .glb lighter (fewer triangles, smaller textures)

## Prerequisites

Install the [Huragok CLI](https://github.com/jorgoose/huragok/releases) on `PATH` or run `go install github.com/jorgoose/huragok/cmd/huragok@latest` with Go 1.25 or later.

For an existing GLB, skip generation. Run `huragok optimize model.glb --max-texture 1024` to write `model.opt.glb` locally without credentials. Add `--faces 60000` if `gltfpack` is on `PATH`. Use a fresh output path and report the before/after counts and sizes.

For generation, run `huragok models` first: it lists every model, whether it takes text and/or images, its price, and whether its keys are set. Never print key values or ask the user to paste them into chat.

- **fal.ai** (`HURAGOK_FAL_KEY`) reaches `fal-trellis2`, `fal-seed3d`, `fal-tripo`, `fal-rodin`, `fal-hunyuan` and `fal-meshy`, plus any fal endpoint as `fal:<endpoint>`.
- **Direct vendors**: `hunyuan` (`HURAGOK_HUNYUAN_SECRET_ID` and `HURAGOK_HUNYUAN_SECRET_KEY`), `meshy` (`HURAGOK_MESHY_KEY`, Meshy Pro or higher), `tripo` (`HURAGOK_TRIPO_KEY`), `rodin` (`HURAGOK_RODIN_KEY`).
- `--concept` also needs `HURAGOK_OPENAI_KEY`; `--faces` needs `gltfpack` on PATH (`npm install -g gltfpack`).

If no keys are set, tell the user which variable to export and stop. Before generation, confirm the selected providers and spending with the user. Quote the available list prices and identify unpriced models or extra concept-image costs. The estimate printed during a run is not a spending limit. Confirm permission to send the input to those services; fal uploads images to a temporary public URL.

## Usage

```bash
huragok create "<prompt>" [--concept] [--providers fal-tripo,rodin] [--faces 60000] [--max-texture 2048] [--out-dir <dir>] [--timeout 10m]
huragok create --from <image.png|image.jpg> [same flags]
huragok view <out-dir>                      # compare the results in the browser (for the user; it blocks until Ctrl-C)
huragok optimize <in.glb> --faces 60000 --max-texture 2048 [-o out.glb]
```

One prompt goes to every selected model's text-to-3D API in parallel; with `--concept` or `--from`, one image goes to every model's image-to-3D API instead. Takes ~1-3 minutes total.

- `--providers`: comma-separated models (names from `huragok models`, or `fal:<endpoint>`). Default: every direct vendor with keys, plus the default fal lineup (about $1.98 per image, $0.98 per prompt) when `HURAGOK_FAL_KEY` is set, skipping fal models of vendors reached directly. To save money, pick one or two models.
- `--concept`: generate one concept image from the prompt with OpenAI, save it as `concept.png`, and send it instead of the prompt. Use it to reach image-only models (`fal-trellis2`, `fal-seed3d`) from a description. Rerunning the same prompt into the same `--out-dir` reuses `concept.png`.
- `--from`: send the user's PNG or JPEG instead of a prompt; don't pass a prompt with it, and don't combine it with `--concept`. Saved as `input.png`/`input.jpg`.
- `--faces N` / `--max-texture N`: reduce triangles and texture sizes. For game props try `--faces 60000 --max-texture 2048`; for mobile or web, `--faces 20000 --max-texture 1024`. The vendor's original is kept as `<model>.source.glb`.
- `--out-dir`: use a fresh directory per asset. Older releases can delete previous models when the input changes. With the same input, successful models replace their result, while failures keep any earlier success.
- `--timeout`: per-model time limit (default `10m`).

## Writing prompts

The prompt is sent as-is. Describe one object: shape, materials, colors, style, and "game prop" or "game asset".

**Length limits (direct vendors):** Hunyuan3D 200 characters, Meshy 800, Tripo and Rodin 1024. Keep prompts under 200 characters when running everything; a vendor whose limit is exceeded fails without being called.

**Moderation:** report the vendor's rejection and ask for a different concept. Don't retry a rejected request automatically.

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

Check `huragok create --help` first. When `--json` and `--max-cost` are available, use them for approved, priced runs. For example, with a $0.20 budget and approval for fal-tripo:
```bash
huragok create "wooden crate" --providers fal-tripo --out-dir runs/crate --max-cost 0.20 --json
```
Parse the single stdout object, including on failure. Check `status`, `error.category`, `error.stage`, `error.message`, `estimated_cost_usd`, `unpriced` and each `results[]` entry's `status`, `file`, `task_id` and `error`. Paths are relative to `output`. `run.json` merges previous successes and can differ from this attempt. A cap rejects any unpriced stage, including generating a new concept. Don't remove a budget to make a request pass. On older versions without a cap, stop if the user specified a spending limit.

Exit 0 includes partial success. On 1 (stage or mixed failure), inspect errors; on 2 (configuration or budget), correct the inputs or stop; on 3 (network, timeout, 5xx or rate limit), check vendor job status before offering a retry; on 130 (interrupted), stop. Older versions use 1 for all non-interrupt failures. Never automatically resubmit paid work.

- **One model failed** → use the models that succeeded, or rerun just that one with `--providers <name>` and the same `--out-dir`
- **`needs an image; use --from or --concept`** → that model is image-only; add `--concept` or pick another model
- **Prompt too long** (`accepts at most N`) → shorten the prompt, or drop that vendor with `--providers`
- **Billing/credit error** (HTTP 402/403, `insufficient balance`, `API_INSUFFICIENT_FUNDS`, `API_SUBSCRIPTION_PLAN_TOO_LOW`) → tell the user to add credits with that vendor or on fal.ai
- **`--faces needs gltfpack on PATH`** → install it (`npm install -g gltfpack`) or drop `--faces`; `--max-texture` works without it
- **Optimizing failed** → the original is in `<model>.source.glb`; tell the user and use it as is
- **Timed out** → check the vendor task ID before proposing a paid retry; a submitted job may still finish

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
for file in static/cargo_crate/*.glb; do
  [ -f "$file" ] && printf '%s: %s\n' "$file" "$(head -c 4 "$file")"
done
```

Tell the user which models succeeded with their triangle counts and costs, suggest `huragok view static/cargo_crate` to compare them, and let them pick which model to keep.
