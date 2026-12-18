# huragok — 3D Asset Generation

Generate 3D models (.glb) from text descriptions or images using the huragok CLI.

## When to use

Use this skill when the user asks to:
- Create, generate, or make a 3D model or game asset
- Replace or regenerate an existing 3D model
- Turn a description or an image (concept art, a screenshot, a sketch) into a .glb file

## Prerequisites

huragok calls each 3D vendor's own API. Every vendor is optional; set the keys for at least one:
- Tencent Hunyuan3D Rapid (`hunyuan`): `HURAGOK_HUNYUAN_SECRET_ID` and `HURAGOK_HUNYUAN_SECRET_KEY` (Tencent Cloud SecretId/SecretKey, both required)
- Meshy (`meshy`): `HURAGOK_MESHY_KEY` (needs a Meshy Pro plan or higher)
- Tripo (`tripo`): `HURAGOK_TRIPO_KEY`
- Rodin / Hyper3D (`rodin`): `HURAGOK_RODIN_KEY`

If none are set, huragok exits with an error listing them; tell the user which keys to set.

`--concept` also needs `HURAGOK_OPENAI_KEY`.

## Usage

```bash
huragok create "<prompt>" [--concept] [--providers meshy,tripo] [--out-dir <dir>] [--timeout 10m]
huragok create --from <image.png|image.jpg> [--providers ...] [--out-dir <dir>] [--timeout 10m]
```

The prompt goes to every selected vendor's text-to-3D API in parallel; with `--concept` or `--from`, one image goes to every vendor's image-to-3D API instead. Takes ~1-3 minutes total.

- `--concept`: generate one concept image from the prompt with OpenAI `gpt-image-2.6-flare`, save it as `concept.png`, and send it to every vendor instead of the prompt. Rerunning the same prompt into the same `--out-dir` reuses `concept.png`; delete it for a new image. If OpenAI rejects the prompt (`moderation_blocked`), rephrase it.
- `--from`: send the user's PNG or JPEG to every vendor; don't pass a prompt with it, and don't combine it with `--concept`. Saved as `input.png`/`input.jpg`. Hunyuan3D needs 128-5000 px per side and ≤ ~4.5 MB; Meshy and Tripo ≤ 20 MB.
- `--providers`: comma-separated vendors to run (`hunyuan`, `meshy`, `tripo`, `rodin`). Default: every vendor whose keys are set. Naming a vendor without its keys is an error.
- `--out-dir`: where the files go (default `huragok-out`). Use one directory per asset. Rerunning the same prompt and image there merges: vendors that succeed replace their model, vendors that fail keep their earlier model. A different prompt or image deletes the old models first.
- `--timeout`: per-vendor time limit (default `10m`).

## Writing prompts

The prompt is sent as-is to each vendor's text-to-3D model. Describe one object: shape, materials, colors, style, and "game prop" or "game asset".

**Length limits:** Hunyuan3D 200 characters, Meshy 800, Tripo and Rodin 1024. Keep prompts under 200 characters when running all vendors; a vendor whose limit is exceeded fails without being called.

**Moderation:** each vendor runs its own content moderation and may reject a prompt the others accept. Weapon words are the most likely to be rejected; prefer terms like sidearm, blaster prop, energy device, handheld prop, game asset.

Good prompt examples:
- `"sci-fi sidearm, compact futuristic handgun prop, sleek angular design, matte gray with blue energy accents, game asset"`
- `"futuristic sci-fi cargo crate, metal panels with glowing blue indicators, weathered surface, game prop"`
- `"alien energy blade, glowing plasma edge, ornate hilt, fantasy game prop"`
- `"military supply container, olive drab, stenciled markings, industrial game prop"`

## Artifacts

In `--out-dir`:
- `<vendor>.glb`: one model per vendor that succeeded (`hunyuan.glb`, `meshy.glb`, `tripo.glb`, `rodin.glb`)
- `concept.png` or `input.png`/`input.jpg`: the image every vendor received, for `--concept` and `--from` runs
- `run.json`: the prompt (absent for `--from`), `image` (`file`, `source` `concept` or `file`, `model` or `path`, `sha256`; absent for text runs), `created_at` (first run of this prompt here), `updated_at` (latest run), and one entry per vendor with `provider`, `status` (`ok`, `failed` or `cancelled`), `file`, `seconds`, `cost` (as the vendor reports it; Hunyuan3D reports none), `task_id` (the vendor's job ID), `error`, and `last_error` (a later failed rerun that kept this `ok` model)

## Error handling

huragok exits 0 if at least one vendor in this run produced a model, 1 if every vendor in this run failed or the setup is wrong, and 130 if interrupted. Always read `run.json` to see which vendors failed and why. Transient vendor errors (rate limits, 5xx, network) are retried automatically.

- **One vendor failed** → use the models that succeeded, or rerun just that vendor with `--providers <vendor>` and the same `--out-dir`
- **Prompt too long** (`accepts at most N`) → shorten the prompt, or drop that vendor with `--providers`
- **Moderation rejection** (e.g. Meshy HTTP 403) → rephrase with the safer terms above and run again
- **Billing/credit error** (HTTP 402, `insufficient balance`, `API_INSUFFICIENT_FUNDS`, `API_SUBSCRIPTION_PLAN_TOO_LOW`) → tell the user to add credits or upgrade their plan with that vendor
- **Timed out** → run again, or raise `--timeout`

## Example

User: "Make me a sci-fi crate model"

```bash
huragok create "futuristic sci-fi cargo crate, metal panels with glowing blue indicators, weathered surface, game prop" --out-dir static/cargo_crate
```

Then verify the output:
```bash
cat static/cargo_crate/run.json
# Each successful model should start with "glTF"
head -c 4 static/cargo_crate/meshy.glb
```

Show the user the vendors that succeeded and let them pick which model to keep.
