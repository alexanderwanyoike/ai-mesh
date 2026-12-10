# ai-mesh

A multi-provider CLI for generating 3D meshes (GLB) from text or images with AI.

Supports [Fal](https://fal.ai/) (Hunyuan3D 3.1, Pixal3D, Tripo, Rodin) and [Meshy](https://www.meshy.ai/) out of the box, with a clean provider interface for adding more. Built to be scripted, batched, and called by agents - one mesh per invocation, the output path on stdout, progress on stderr.

It is the mesh half of a composable pair with [ai-img](https://github.com/alexanderwanyoike/ai-img): `ai-img` turns a prompt into an image, `ai-mesh` turns an image into a mesh.

## Installation

### From release binaries

Download a prebuilt binary from the [Releases](https://github.com/alexanderwanyoike/ai-mesh/releases) page (Linux, macOS, Windows; amd64 and arm64).

### From source

```bash
go install github.com/alexanderwanyoike/ai-mesh@latest
```

### Build locally

```bash
git clone https://github.com/alexanderwanyoike/ai-mesh.git
cd ai-mesh
make build
```

## Quick Start

1. Set the API key for the provider you want:

```bash
export FAL_API_KEY="your-key-here"     # for fal
export MESHY_API_KEY="your-key-here"   # for meshy
```

2. Generate a mesh from an image:

```bash
ai-mesh -i character.png -o character.glb
```

3. Pick a different model on the same host with `-m`:

```bash
ai-mesh -p fal -m tripo -i character.png -o character.glb
```

4. Generate a mesh from a text prompt (Meshy):

```bash
ai-mesh -p meshy "a low-poly treasure chest" -o chest.glb
```

## Configuration

ai-mesh needs an API key for the provider you use. There are three ways to set
one, resolved in this order of precedence:

1. **`--api-key` flag** (per call, handy for agents):
   ```bash
   ai-mesh -p meshy -k "$MY_KEY" "a chest" -o chest.glb
   ```
2. **Environment variable**:
   ```bash
   export FAL_API_KEY="..."      # for -p fal
   export MESHY_API_KEY="..."    # for -p meshy
   ```
3. **Config file** (persistent, no shell env needed):
   ```bash
   ai-mesh config set fal "your-fal-key"
   ai-mesh config set meshy "your-meshy-key"
   ```

The config file is stored at `~/.ai-mesh/config.json` with `0600` permissions.

| Provider | Env Variable | Get a key |
|----------|-------------|-----------|
| Fal      | `FAL_API_KEY`   | [Fal dashboard](https://fal.ai/dashboard/keys) |
| Meshy    | `MESHY_API_KEY` | [Meshy API](https://www.meshy.ai/api) |

A **provider** (`-p`) is the host you authenticate against; the **model** (`-m`)
is the generator it runs. Fal is a hosting platform - it runs several third-party
models (`hunyuan3d`, `pixal3d`, `tripo`, `rodin`) behind one `FAL_API_KEY`. So you
authenticate once per host, then switch models freely with `-m`.

### Managing stored keys

```bash
ai-mesh config set <provider> <key>   # store a key
ai-mesh config get <provider>         # show it (masked)
ai-mesh config list                   # status for every provider
ai-mesh config unset <provider>       # remove a stored key
ai-mesh config path                   # print the config file path
```

## Usage

```
ai-mesh [flags] ["prompt"]
```

Provide a `"prompt"` (text-to-3d) or an `--input` image (image-to-3d). The result
is downloaded and written to the `--output` path; the path is echoed to stdout.

### Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--provider` | `-p` | `fal` | Provider (host): `fal`, `meshy` |
| `--model` | `-m` | per-provider | Model within the provider (fal: `hunyuan3d`/`pixal3d`/`tripo`/`rodin`) |
| `--output` | `-o` | `output.glb` | Output file path |
| `--input` | `-i` | | Input image for image-to-3d |
| `--api-key` | `-k` | | API key (overrides env var and config) |
| `--faces` | | `50000` | Target face/polygon count (Meshy: only used when passed, see below) |
| `--pbr` | | `false` | Request PBR material maps |
| `--topology` | | | Meshy only: `triangle` or `quad` faces; implies a remesh |
| `--pose` | | | Meshy only: `a-pose` or `t-pose` |
| `--no-wait` | | `false` | Submit the job, print its ID, and exit (don't block) |
| `--timeout` | | `30` | Minutes to wait for a job before giving up |

## Providers and models

`-p` picks the host you authenticate against; `-m` picks the model it runs.

```bash
ai-mesh -i x.png                    # fal + hunyuan3d (the defaults)
ai-mesh -p fal -m tripo -i x.png    # a different model on the same host
ai-mesh -p meshy -m meshy-6 "chest" # a different host
```

### Fal (default host) - image-to-3d

Requires `FAL_API_KEY`. Fal is a hosting platform that re-runs several
third-party models. Image input only; a bare text prompt returns a hint to pass
an image or use Meshy.

| Model (`-m`) | Origin | Notes |
|--------------|--------|-------|
| `hunyuan3d` (default) | Tencent | High quality, up to 1.5M faces. `--faces`, `--pbr`. |
| `hunyuan3d-rapid` | Tencent | Faster / cheaper tier. |
| `pixal3d` | TencentARC | Pixel-aligned. `--faces` -> decimation target; `--pbr` n/a. |
| `tripo` | VAST | Fast, strong geometry. `--faces` -> face limit; `--pbr`. |
| `rodin` | Deemos | Premium. `--pbr` -> PBR else Shaded; `--faces` n/a (quality tiers). |

Advanced: `-m` also accepts a raw Fal endpoint id (e.g.
`-m fal-ai/some-model/image-to-3d`) as a passthrough for models not listed here.

### Meshy (host) - text-to-3d and image-to-3d

Requires `MESHY_API_KEY`. ai-mesh uses Meshy API v2. Image input runs Meshy's
image-to-3d and a text prompt runs Meshy's text-to-3d. Each one makes a textured
model in one task. Meshy API v1 and the text-to-3d preview and refine steps stop
working on 2027-03-15, and ai-mesh does not use them.

| Model (`-m`) | Notes |
|--------------|-------|
| `latest` (default) | Meshy's newest standard model. Meshy moves it to each new model. It is Meshy 7.5 as of 2026-12 |
| `meshy-7.5` | Meshy 7.5, pinned |
| `meshy-7.1` | Meshy 7.1, pinned |
| `meshy-6` | Meshy 6 |
| `meshy-6-lite` | Meshy 6 Lite; remeshes by default |
| `meshy-t2` | Smart Topology, 100 to 15000 faces (Meshy default 4000) |
| `meshy-t2.5` | Smart Topology, 100 to 30000 faces (Meshy default 15000) |
| `meshy-smart-topology-latest` | Meshy's newest Smart Topology model. Meshy moves it to each new one. It is Meshy T2.5 as of 2026-12: 100 to 30000 faces (Meshy default 15000) |

`meshy-5` is retired; Meshy rejects it with a 400.

Use a pinned model such as `meshy-7.5` to get the same results over time.
`latest` changes when Meshy releases a new model.

#### Smart Topology

`-m meshy-t2`, `-m meshy-t2.5` and `-m meshy-smart-topology-latest` build the
mesh directly at the face count you ask for instead of generating a dense mesh
and remeshing it, which Meshy recommends for game assets. Meshy picks Smart
Topology from the model name. ai-mesh leaves out the options that Smart Topology
ignores (remeshing, image enhancement, lighting removal). Pass `--faces` to set
the count. Without it, Meshy uses the model's default, because the `--faces`
default of 50000 is outside every Smart Topology range. Smart Topology meshes
are triangles only, so `--topology quad` is refused.

```bash
ai-mesh -p meshy -m meshy-t2.5 -i hero.png --faces 25000 --pose a-pose -o hero.glb
```

#### Face count and remeshing

The standard models (`latest`, `meshy-7.5`, `meshy-7.1`, `meshy-6`) return
Meshy's native, dense mesh and only honour a face count when they remesh. A
Meshy 7.5 mesh often has 2 to 3 times the faces of a Meshy 7.1 mesh, and its
GLB file is 2 to 3 times larger. ai-mesh therefore turns remeshing on only when
you pass `--faces` (or `--topology`), so a plain run keeps the native mesh:

```bash
ai-mesh -p meshy -i hero.png -o hero.glb                       # native mesh
ai-mesh -p meshy -i hero.png --faces 25000 -o hero.glb         # remeshed to 25000 triangles
ai-mesh -p meshy -i hero.png --faces 25000 --topology quad -o hero.glb
```

Remeshing accepts 100 to 300000 faces. `meshy-6-lite` remeshes even without
`--faces`, so it uses the 50000 default.

#### Textures

Meshy API v2 paints the mesh with a separate texture model. ai-mesh picks the
texture model that Meshy's migration guide gives for each model:

| Model (`-m`) | Texture model |
|--------------|---------------|
| `meshy-6-lite` | `meshy-6-lite` (2K) |
| every other model | `meshy-7` (PBR maps, works with every model) |

The textures stay the same as on API v1, except for `meshy-6`. v2 has no Meshy 6
texture model, so `meshy-6` uses `meshy-7`, the closest match. The texture model
does not change the price.

Both texture models make PBR maps, so `--pbr` works with every Meshy model.

#### Pose

`--pose a-pose` or `--pose t-pose` asks Meshy to generate the character standing
in that pose, the usual starting point for rigging. It works with every Meshy
model, for image-to-3d and text-to-3d.

### Rigging and animation (Meshy)

Meshy can rig a humanoid biped and apply clips from its animation library. A
Meshy run prints its task id to stderr (`Submitted meshy job <id>`); that id
feeds the rig step, whose id feeds the animate step.

```bash
ai-mesh -p meshy -m meshy-t2.5 -i hero.png --faces 25000 --pose a-pose -o hero.glb
# Submitted meshy job 0193...  (the model task id)
ai-mesh rig check 0193...
ai-mesh rig 0193... --height 1.8 --skeleton mixamo --fingers -o hero-rigged.glb
# Submitted meshy rig job 0194...  (the rig task id)
ai-mesh actions walk
ai-mesh animate 0194... --action 14 --action 0 -o hero-anims.glb
```

- `ai-mesh rig check <model task id>` checks whether Meshy can rig and animate
  a model. It costs one credit and does not rig the model. It prints JSON with
  `riggable`, `animatable`, `animation_type`, and `reasons`. Use a successful
  Meshy model task id, not a local GLB. See the [rigging check API](https://docs.meshy.ai/api/v2/rigging-check).
- `ai-mesh rig <model task id | file.glb>` rigs a textured humanoid (at most
  380,000 triangles, facing +Z) and saves the rigged GLB. A `.glb` path (up to
  100 MB) is uploaded instead of a task id. `--height` is the character height
  in meters (default 1.7). `--height 0` keeps the model's own size.
  `--skeleton <template>` defaults to `mixamo`. Use `--skeleton meshyrig` to keep
  the older Meshy bone names. The [rigging API](https://docs.meshy.ai/api/v2/rigging)
  lists all supported skeleton templates. `--fingers` adds finger bones.
  The files are in meters. `--basic-animations` also saves Meshy's walking and
  running clips as `<output>-walking.glb` and `<output>-running.glb` when
  Meshy provides them.
- `ai-mesh animate <rig task id> --action <id>` applies one library action to
  the v2 rig task id. Repeat `--action` (up to 10) to get one GLB holding a clip
  per action.
- `ai-mesh actions [search] [--category X] [--sub-category Y]` lists the library
  as id, name, category and sub-category. Categories are `WalkAndRun`,
  `BodyMovements`, `DailyActions`, `Fighting` and `Dancing`. Listing is free.

All four commands read the Meshy key (`--api-key`, `MESHY_API_KEY`,
or `ai-mesh config set meshy`). The `rig`, `rig check` and `animate` commands
also take `--timeout`.

## Composing

`ai-mesh` does one thing, so it pipes cleanly into batches, agents, and other tools.

### Text -> image -> mesh (with ai-img)

```bash
ai-img "a stone golem, T-pose, plain background" -o golem.png
ai-mesh -i golem.png -o golem.glb
```

### Batch a folder of images

```bash
for img in refs/*.png; do
  ai-mesh -i "$img" -o "meshes/$(basename "${img%.png}").glb"
done
```

### In a script / agent

stdout is just the output path, so it chains:

```bash
mesh=$(ai-mesh -i hero.png -o hero.glb)
blender --background --python import_glb.py -- "$mesh"
```

## Long jobs: fire-and-forget

Some models (notably Fal's `pro` tier) can spend many minutes in cold-start and
queue before compute even begins. Two things help:

- `--timeout <minutes>` (default 30) bounds the wait, generous enough that a slow
  cold-start won't discard a job the provider is still running (and that you paid
  for).
- `--no-wait` submits the job, prints its **ID**, and exits immediately. Retrieve
  the result whenever it's ready with `fetch` (free - no re-generation):

```bash
id=$(ai-mesh -p fal -m tripo -i hero.png --no-wait)
# ... do other work ...
ai-mesh fetch fal "$id" -m tripo -o hero.glb
```

A run that waits also prints each job ID to stderr as soon as it is submitted
(`Submitted <provider> job <id>`), so an interrupted wait can still be fetched.

Pass the same `-m` to `fetch` as you submitted with - Fal routes fetch-by-id
through a per-model app base. `--no-wait` prints the exact `fetch` command
(with `-m`) to copy. It works for every Fal and Meshy run, including Meshy
text-to-3d.

## Development

```bash
make build     # Build binary
make test      # Run tests
make clean     # Remove binary
make install   # go install
```

## License

MIT
