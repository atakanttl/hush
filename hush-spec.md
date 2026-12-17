# `hush` — Engineering Specification

> **Purpose:** Feed this document to a coding agent to build `hush`, a tiny terminal ambient soundscape & focus mixer in Go + Bubble Tea. It synthesizes noise, rain, wind, ocean waves, a harmonic drone, and fireplace crackle procedurally in real time — no audio sample files, no browser tabs, no subscriptions.
>
> **How to read this spec:** Numbers are requirements; adjectives are not. Where a target says "tune by ear", produce WAVs with `hush render` (§2.2) for a human to listen to — never claim audio *sounds* good without that. Build in the milestone order of §8.

---

## 1. Problem & Goals

Browser ambient-noise tabs eat RAM, get lost in tab bars, or sit behind subscriptions. Sample packs bloat binaries and loop audibly.

**Goals:**
1. **100% procedural real-time DSP in Go:** seamless stereo soundscapes at 44.1 kHz, zero bundled audio files, no audible periodicity (all slow motion driven by smoothed *random* modulators, not fixed-period LFOs, except where noted).
2. **7 channels**, each calibrated to the same loudness at 100% (§4.3):
   - **Brown** — deep warm rumble
   - **Pink** — soft balanced steady air
   - **Rain** — filtered bed + dense micro-impacts + sparse larger drops
   - **Wind** — gusting, drifting resonant air
   - **Waves** — slow surf swells that wash in and recede
   - **Drone** — warm harmonic pad in a selectable key
   - **Fire** — hearth roar + clustered crackles + ember thumps
3. **Click-free by construction and by test:** every gain change (slider, mute, solo, preset, pause, sleep, quit, key change) is a sample-accurate ramp; verified by objective tests (§7), not by ear.
4. **Controlled gain staging:** loudness-calibrated channels → bus compressor → soft-knee safety clipper. Summing all 7 channels at 100% never exceeds full scale and built-in presets never touch the clipper.
5. **Focus (Pomodoro) & sleep timers:** focus/break loop with a synthesized bell; sleep timer with a smooth fade.
6. **Calm Bubble Tea TUI + headless mode + offline render:** sliders, presets (built-in + custom), timers, an unobtrusive level visualizer, themes, and `hush render` to write WAVs.
7. **No CGO required** on macOS, Windows, or Linux, via `github.com/ebitengine/oto/v3` (CoreAudio on macOS, WASAPI on Windows, PulseAudio with ALSA fallback on Linux — all pure Go in oto v3.5+).

**Budgets (requirements):**
| Budget | Target |
|---|---|
| Slider move → audible change | ≤ 150 ms |
| CPU, all 7 channels at 100% | rendering 1 s of audio ≤ 25 ms on Apple M1 (≈ 2.5% of one core) — `BenchmarkMixerAll` |
| CPU, typical 3-channel preset | ≤ 12 ms per rendered second — `BenchmarkMixerPreset` |
| CPU while paused (after fade) | generators not run; mixer emits zeros |
| Heap allocations in `Mixer.Read` after warm-up | 0 |
| Binary size | < 12 MB |

---

## 2. CLI Interface

```text
hush [flags]                                  # Interactive TUI mixer (fades in the starting preset)
hush --no-tui --preset "Rainy Night"          # Headless playback (background / tmux)
hush --list-presets                           # Print built-in + saved presets and exit (never opens audio)
hush render [render-flags] <out.wav>          # Offline render to WAV (never opens audio)
```

### 2.1 Flags
| Flag | Default | Description |
|---|---|---|
| `--preset <name>` | config `last_preset`, else `Deep Work` | Starting preset. Matching is case-insensitive with whitespace collapsed. Unknown name → error listing available presets, exit 1. |
| `--volume <0-100>` | config `master`, else `75` | Initial master slider position (perceptual taper, §4.2) |
| `--focus <dur>` | `""` | Start focus timer immediately |
| `--break <dur>` | `5m` | Break length after each focus period |
| `--sleep <dur>` | `""` | Fade out over the final `min(15s, dur)` then stop (§6.3) |
| `--key <note>` | preset key, else `C` | Drone root: `C`, `D`, `Eb`, `F`, `G`, `A`, `Bb` (case-insensitive) |
| `--no-tui` | `false` | Run headless |
| `--list-presets` | `false` | List presets and exit |
| `--theme <name>` | config, else auto (§5.5) | TUI theme |
| `-h, --help` | | Print usage |

- Durations: Go syntax (`25m`, `1h30m`); a bare integer means minutes. Must be `> 0` and `≤ 24h`.
- Invalid flag values → usage on stderr, exit 2.
- If stdout is not a TTY and `--no-tui` is not set, behave as `--no-tui` and print one notice to stderr.

### 2.2 `hush render`
```text
hush render [--preset <name>] [--channel <name>]... [--seconds 30] [--key C] [--seed 1] [--volume 100] <out.wav>
```
- Renders through the exact same `Mixer.Read` path used for playback (no audio device), so it is the reference for listening tests and objective analysis.
- Output: 32-bit float WAV (format tag 3), 44.1 kHz, stereo.
- `--channel` (repeatable) solos channels at 100%, overriding `--preset`.
- Deterministic: same flags + `--seed` → byte-identical file.
- The render starts with the normal startup fade-in and ends with the normal 200 ms quit fade.

### 2.3 Headless behaviour
- Prints nothing to stdout. Timer transitions are logged to stderr as single lines (e.g. `hush: focus 1 done · break 5:00`).
- `SIGINT`/`SIGTERM`/`SIGHUP` → quit fade (§4.6), exit 0. A second signal during the fade → immediate exit 130.
- No audio device available → `hush: no audio output device available (hush render can still write WAVs)`, exit 1.

---

## 3. Architecture & Package Layout

```text
hush/
├── cmd/hush/
│   ├── main.go               # flag parsing, mode dispatch (tui / headless / render / list)
│   └── main_test.go          # flag validation, --list-presets output, render smoke test
├── internal/
│   ├── dsp/
│   │   ├── rng.go            # xorshift64* per generator, seeded via splitmix64 (never math/rand on the audio thread)
│   │   ├── filters.go        # 1-pole LP/HP, DC blocker, TPT state-variable filter, RBJ biquads
│   │   ├── mod.go            # smoothed-random modulators, sine LFOs, raised-cosine envelopes
│   │   ├── stereo.go         # equal-power pan, M/S width stage
│   │   ├── voices.go         # fixed-size voice pools, Poisson & clustered event schedulers
│   │   ├── gen_noise.go      # Brown, Pink
│   │   ├── gen_rain.go
│   │   ├── gen_wind.go
│   │   ├── gen_waves.go
│   │   ├── gen_drone.go
│   │   ├── gen_fire.go
│   │   ├── bell.go
│   │   ├── taper.go          # perceptual slider → gain curve
│   │   ├── bus.go            # bus compressor + soft-knee clipper
│   │   ├── mixer.go          # io.Reader engine: block renderer, atomic params, ramps, meters
│   │   ├── calibration.go    # per-channel trim table
│   │   └── *_test.go
│   ├── dsp/analysis/         # FFT + Welch PSD, Goertzel, K-weighted loudness, correlation, click detector (used by tests)
│   ├── audio/
│   │   ├── player.go         # oto/v3 wrapper: 44.1 kHz, 2 ch, float32 LE; buffer sizing; drain-and-close
│   │   └── wav.go            # float32 WAV writer for `hush render`
│   ├── timer/
│   │   ├── timer.go          # focus/break state machine + sleep timer, injectable clock
│   │   └── timer_test.go
│   ├── preset/
│   │   ├── preset.go         # built-ins, custom presets, versioned config persistence
│   │   └── preset_test.go
│   └── tui/
│       ├── keys.go           # single binding table per mode (source of truth for footer, help, conflict test)
│       ├── themes.go         # themes as values (no mutable global style vars)
│       ├── tui.go            # Bubble Tea model, tick loop
│       ├── view.go           # responsive layout, cards, footer, help sheet, picker, save input
│       └── tui_test.go
├── Makefile
├── go.mod                    # go 1.25; ebitengine/oto/v3 v3.5.x; charmbracelet/bubbletea v1.x; charmbracelet/lipgloss v1.x
├── LICENSE                   # MIT
└── README.md
```

**Dependency pins:** oto v3.5.x requires Go 1.25 (v3.4.0 is the last release supporting Go 1.24). Bubble Tea and Lip Gloss are pinned to **v1** — this spec uses v1 key APIs (`tea.KeyMsg`, `msg.Runes`, `msg.Paste`); do not use v2.

---

## 4. Audio Engine (`internal/dsp`, `internal/audio`)

### 4.1 Stream format & threading
- **44,100 Hz, stereo, `oto.FormatFloat32LE`.** oto mixes in float32 internally, so int16 would only add quantization (and need dither on quiet fade tails).
- **Buffers:** `NewContextOptions.BufferSize = 40ms` **and** `player.SetBufferSize(2048 frames × 8 bytes)` (≈ 46 ms). oto's per-player buffer defaults to **0.5 s**; without `SetBufferSize` the latency budget is impossible. Keep both values as constants in `audio/player.go`; raise them only if underruns are observed.
- Wait on oto's ready channel and check `Context.Err()` before creating the player.
- **Block rendering:** `Mixer.Read(p []byte)` renders in internal blocks of `MaxBlock = 256` frames (≈ 5.8 ms) into preallocated scratch buffers and converts to bytes. Atomic parameters are read once per block.
- **Audio thread owns all DSP state.** Generators, filters, ramps and voices are touched only inside `Read`. Other goroutines (TUI, timers, signal handlers) only write atomics through the Mixer control API.
- **Hot path rules:** no locks, no channel ops, no allocations, no `math/rand`, no logging, no `fmt`.
- **Numeric rules:** DSP math in `float64`, I/O buffers `float32`. Oscillator phases are `float64` wrapped to `[0, 1)` (never an unbounded accumulator). Voices are released when their envelope drops below −100 dB (`1e-5`) so decaying states never reach denormals.

### 4.2 Perceptual taper (`taper.go`)
All sliders (channel levels, master, internal fade) are **positions** `x ∈ [0, 1]` mapped to gain:
```text
Taper(x) = 10^(2·(x − 1))          for x ≥ 0.05   (40 dB range: 75% ≈ −10 dB, 50% = −20 dB)
Taper(x) = Taper(0.05) · x / 0.05  for x < 0.05   (linear to true zero)
```

### 4.3 Gain staging & bus
Signal flow per block:
```text
gen_i → ×calib_i → ×Taper(level_i) ─┐
                                    Σ → ×Taper(master) → ×Taper(fade) → + bell → compressor → soft clipper → out
```
- **Channel calibration:** each generator at level 100% measures **−18 LKFS ± 1.5 dB** (ungated ITU-R BS.1770 K-weighted loudness, 20 s render), with sample peak ≤ −1 dBFS. The calibration constants live in `calibration.go`, are tuned until the tests pass, and may then be adjusted by ear ±3 dB (tests use the table).
- **Compressor:** stereo-linked peak envelope follower (attack 5 ms, release 500 ms), threshold −6 dBFS, ratio 3:1, 6 dB soft knee. Gain computed per block and interpolated per sample.
- **Soft clipper (safety only):** linear below `t = 0.7`; above it `y = sign(x)·(t + (1−t)·tanh((|x|−t)/(1−t)))`. This is continuous in value and slope at `t`, and output stays strictly below 1.0.
- **Bell routing:** the bell is added after the fade stage, so it still sounds when audio is paused. Its gain is `max(Taper(master), 0.05) × bellLevel` (it follows master volume but never goes inaudible).

### 4.4 Ramps (click-free parameter changes)
Every parameter (7 channel levels, master, fade) has:
- an atomic **target position** (`atomic.Uint32` holding `math.Float32bits`); and
- an atomic **ramp duration in ms**, which writers set *before* the target.

Audio thread, once per block: if the target changed since the last block, start a **linear ramp in position space** from the current position to the target over the ramp duration. It then evaluates `Taper(position)` at the block boundary and **linearly interpolates gain per sample** within the block. Ramps in position space are perceptually even, and per-sample interpolation means zero discontinuities.

| Change | Ramp |
|---|---|
| Slider nudge, mute, solo | 50 ms |
| Preset switch (crossfade) | 1500 ms |
| Startup fade-in | 1500 ms |
| Pause / resume | 300 ms |
| Sleep fade | `min(15s, sleep duration)` |
| Quit | 200 ms |

- **Drone key change:** an atomic target root frequency. The audio thread glides `log(freq)` linearly over 2 s; partial ratios stay locked to the root.
- **Bell trigger:** an atomic counter. The audio thread starts a bell voice (2-voice pool) when the counter changes.

### 4.5 Mixer control API
```go
func NewMixer(cfg MixerConfig) *Mixer                 // seed, initial positions, key; preallocates everything
func (m *Mixer) Read(p []byte) (int, error)           // audio thread only; never returns an error
func (m *Mixer) SetLevel(ch Channel, pos float32, ramp time.Duration)
func (m *Mixer) SetMaster(pos float32, ramp time.Duration)
func (m *Mixer) SetFade(pos float32, ramp time.Duration)   // pause / sleep / startup
func (m *Mixer) BeginQuit(ramp time.Duration)               // fade → 0 AND bell gain → 0 over the same ramp
func (m *Mixer) SetDroneKey(k Key)
func (m *Mixer) RingBell()
func (m *Mixer) Meters() Meters                       // lock-free snapshot for the visualizer
func (m *Mixer) Silent() bool                         // fade at 0, its ramp complete, no bell ringing, ≥1 zero block emitted
```
- **Mute/solo live in the UI layer.** The UI computes each channel's effective position (`0` when inaudible) and calls `SetLevel`, so the mixer has no mute/solo logic.
- **Silent channel skipping:** a channel whose current and target positions are both 0 is not rendered (its state freezes; it resumes from gain 0, so there is no click). When fade is 0 and its ramp is complete, no generators run.
- **Meters:** per block, the audio thread computes per-channel and master L/R RMS and smooths it (attack 50 ms, release 400 ms). Results are published to fixed atomic slots (`[7]atomic.Uint32`, plus 2 for master). Tearing across slots is acceptable.

### 4.6 Quit & drain (`audio/player.go`)
1. `BeginQuit(200ms)`. The bell bypasses the pause and sleep fades, but not the quit fade, so a ringing bell is never cut off abruptly.
2. Wait until `Mixer.Silent()` (poll every 5 ms, hard timeout 1 s).
3. Sleep for the device buffer + player buffer + 20 ms, so the samples already queued before silence finish playing.
4. Close the player and context.

### 4.7 Shared DSP building blocks
- **RNG:** xorshift64* per generator instance, seeded from the master seed via splitmix64. `Float()` returns uniform `[-1, 1)`.
- **Smoothed-random modulator (`mod.go`):** every `T ∈ [Tmin, Tmax]` seconds (random), pick a new random target in `[lo, hi]` and move to it along a raised-cosine curve. Evaluated at block rate. This is the default for all slow motion.
- **Event schedulers (`voices.go`):** Poisson arrivals via exponential inter-arrival times (`−ln(U)/rate`); a clustered variant (§4.8.7) for fire. **Voice pools** are fixed arrays; when full, the quietest voice is stolen. No allocations.
- **Filters:** a TPT/Zavalishin state-variable filter for anything modulated (stable under modulation; coefficients updated per block); RBJ biquads for static filters; 1-pole LP/HP; DC blocker.
- **Stereo width stage (`stereo.go`):** from independent L/R sources, compute `M=(L+R)/2` and `S=(L−R)/2`, high-pass `S` at 150 Hz (1-pole), scale `S` by `width` (default 0.7), then `L=M+S`, `R=M−S`. Lows stay near-mono (comfortable on headphones) and highs are wide.
- **Panning:** equal-power, `l = cos(p·π/2)`, `r = sin(p·π/2)`.

### 4.8 Generators
```go
const MaxBlock = 256

type Generator interface {
    Name() string
    // Render overwrites l and r (len(l) == len(r) <= MaxBlock) with the next frames.
    // Must not allocate, block, or touch state shared with other goroutines.
    Render(l, r []float32)
}
```
All levels below are relative and get normalized by calibration (§4.3). Final spectral and level details are tuned by ear with `hush render`, within the constraints tested in §7.

1. **Brown (`BrownGen`)**
   - Independent L/R white → leaky integrator `y = 0.996·y + 0.045·w` (≈ 28 Hz corner, giving −6 dB/oct above it) → DC blocker at 20 Hz → gentle 1-pole LP at 1 kHz → width stage.
   - **No** low-pass in the 100–300 Hz range: it must stay audible on laptop speakers.
2. **Pink (`PinkGen`)**
   - Independent L/R Paul Kellet 7-pole filter (`b0..b6`, output ×0.11) → 1-pole LP at 8 kHz (fatigue) → width stage.
3. **Rain (`RainGen`)**
   - **Bed:** pink noise → 2nd-order HP 400 Hz → 2nd-order LP 5 kHz → width stage. Level breathes ±2 dB via a smoothed-random modulator (`T` = 8–20 s).
   - **Micro-impacts:** Poisson, mean ≈ 400/s (total, not per side). Each is a white-noise burst with exponential decay τ = 0.5–3 ms through a band-pass with random center 2–8 kHz (coefficients computed at trigger). Amplitude is log-uniform over 24 dB, pan uniform 0–1. Together they read as dense rain texture, not individual drips.
   - **Drops:** Poisson, 4–10/s. Each is a louder noise burst (τ 2–6 ms, center 1–4 kHz), optionally layered with a quiet "plink": a sine with an upward chirp (start 1.5–4 kHz, rising 20–40% over 5–15 ms, τ 3–8 ms, −12 dB relative to the burst). Pan 0.1–0.9.
   - **Intensity:** a smoothed-random modulator varies both event rates ±30% (`T` = 20–60 s).
   - Voice pool: 64.
4. **Wind (`WindGen`)**
   - Pink noise feeds two SVF band-pass filters (Q 2–4). One is panned 0.3, the other 0.7.
   - Each filter's center frequency follows its own smoothed-random modulator (`T` = 4–12 s) over 150–900 Hz.
   - **Gusts:** a smoothed-random amplitude envelope (−12 dB to 0 dB, `T` = 3–10 s) per filter, coupled to that filter's center (`center += 0.4·gust·range`): louder gusts are brighter.
   - A quiet LP-filtered (600 Hz) noise floor at −20 dB keeps it from ever dropping to silence.
5. **Waves (`WavesGen`)**
   - **Surge envelope:** each wave has a random period of 6–12 s. Rise is a raised cosine over 35% of the period, decay is exponential over the remaining 65%. Peak is random from −4 to 0 dB, and 15% of waves start a "set" of 2–3 larger waves.
   - **Source:** a brown + pink mix through an SVF low-pass whose cutoff follows the envelope, from 400 Hz at the trough to 3 kHz at the crest, so crests hiss as they wash in.
   - **Stereo:** each wave's pan center is random in 0.3–0.7 and drifts slowly; then the width stage.
   - The floor never drops more than 24 dB below peak.
6. **Drone (`DroneGen`)**
   - Root octave by key (keeps the fundamental in 55–100 Hz): `C2 65.41`, `D2 73.42`, `Eb2 77.78`, `F2 87.31`, `G2 98.00`, `A1 55.00`, `Bb1 58.27`.
   - **Partials are harmonic ratios** of the root (pure intervals, no equal-temperament beating):

     | Ratio | Interval (key C) | Level | Pan |
     |---|---|---|---|
     | 1 | C2 | 0 dB | 0.5 |
     | 2 | C3 | −3 dB | 0.35 |
     | 2 (+0.35 Hz) | C3 chorus | −6 dB | 0.65 |
     | 3 | G3 | −8 dB | 0.4 |
     | 4 | C4 | −14 dB | 0.6 |
     | 5 | E4 | −20 dB | 0.5 |

   - Each partial has its own slow sine amplitude LFO (0.03–0.07 Hz, mutually incommensurate rates, random initial phase, depth ±3 dB) — the one place periodic LFOs are allowed.
   - Sines come from `math.Sin` or a 4096-entry table with linear interpolation.
   - On laptop speakers the fundamental is inaudible; partials 2–5 carry the chord. This is intended.
7. **Fire (`FireGen`)**
   - **Hearth:** brown noise → LP 300 Hz, plus a soft hiss (pink → band-pass 1–4 kHz) at −18 dB. Both are modulated by a flicker modulator (smoothed-random, `T` = 0.8–3 s, ±4 dB).
   - **Crackle (clustered):** cluster starts are Poisson at ≈ 2/s. Each cluster fires 1–6 pops spaced 5–60 ms apart. A pop is a white-noise impulse with decay τ 1–6 ms through a band-pass with random center 800 Hz–3.5 kHz and Q 1.5–4. Amplitude is log-uniform over 18 dB, pan 0.15–0.85. Crackle peaks must stay ≤ −6 dBFS at level 100%.
   - **Embers:** Poisson 0.2–0.5/s. Each is a soft damped sine at 150–250 Hz with τ 15–30 ms.
   - Voice pool: 32.

### 4.9 Bell (`bell.go`)
- Singing-bowl model with fundamental `f0 = 528 Hz` and **inharmonic partials**:

  | Ratio | Level | Decay τ |
  |---|---|---|
  | 1.00 | 0 dB | 2.2 s |
  | 2.76 | −6 dB | 1.4 s |
  | 5.40 | −12 dB | 0.8 s |
  | 8.93 | −20 dB | 0.45 s |

- Each partial is a detuned pair (±0.4 Hz) split L/R for shimmer.
- 4 ms raised-cosine attack. The voice is released below −80 dB.

---

## 5. Interactive TUI (`internal/tui`)

Calm, minimal, keyboard-only. Use single-width symbols only (no emoji — ambiguous widths break layout). Respect `NO_COLOR`.

### 5.1 Layout
- **Header (exactly 1 line):** `♪ hush` · preset name · state pill (`▶ playing` / `⏸ paused` / `☾ slept`) · focus countdown (if active) · sleep countdown (if active) · `vol 75%`.
  - When too wide: move the timer segments to the status card, then truncate the preset name with `…`.
- **Narrow layout (width < 100), stacked:**
  - Channels card: 7 rows + border = 9 lines.
  - Status card: presets line, timer line, 2-line visualizer.
  - Fits 80×24 with room to spare.
- **Wide layout (width ≥ 100):** channels card on the left (≈ 55%), status card on the right.
- **Channel row:** cursor `›` · symbol · name · `M`/`S` pills · slider (`████████████░░░░`, width grows with the terminal) · `75%` · mini level meter (from `Mixer.Meters()`).
- **Presets line:** full names when they fit (`1 Deep Work  2 Rainy Night  3 Cabin Fire  4 Midnight Drone  5 Ocean`); otherwise short names (`1 Deep  2 Rain  3 Cabin  4 Midnight  5 Ocean`); otherwise numbers only. The active preset is highlighted; `*` marks a modified mix.
- **Timer line:** `Focus #2 · 24:12 left` + progress bar, `Break · 3:40 left`, or `f start 25m focus · g length`.
- **Visualizer:** calm by design. Per-channel mini meters, plus a 2-line master level history sparkline (one column per 250 ms, scrolling slowly). No raw waveform. `v` hides it.
- **Footer (exactly 1 line, never wraps):** items in display order
  `↑↓ channel  ←→ level  space pause  1-5 preset  p presets  f focus  m mute  t theme  ? help  q quit` (98 cols).
  - When too wide, drop items in reverse priority until it fits. Priority, highest first: `? help`, `q quit`, `↑↓ channel`, `←→ level`, `space pause`, `1-5 preset`, `f focus`, `m mute`, `p presets`, `t theme`.
  - At 80 cols: `↑↓ channel  ←→ level  space pause  1-5 preset  f focus  m mute  ? help  q quit` (78).
  - `? help` and `q quit` are always shown.
- **Overlays:**
  - `?` — the grouped shortcut sheet (two columns, must fit 80×24) replaces the status card in wide layout, and the whole main area in narrow layout.
  - `p` — the preset picker.
  - `P` — the save prompt.
  - `esc` closes any overlay.

### 5.2 Keybindings
`keys.go` holds one binding table per mode (normal, picker, save-input, confirm). The footer and help sheet are generated from it, and a test asserts no key is bound twice within a mode.

| Key | Action |
|---|---|
| `↑`/`↓`, `k`/`j` | Select channel |
| `←`/`→`, `h`/`l` | Selected channel −/+ 5% (`H`/`L`: ±1%) |
| `-` / `+` (`=`), `[` / `]` | Master −/+ 5% |
| `m` / `s` | Toggle mute / solo on selected channel |
| `u` | Clear all mutes and solos |
| `space` | Pause / resume (300 ms fade) |
| `1`–`5` | Load built-in preset (1.5 s crossfade) |
| `p` | Preset picker: built-ins + custom; `enter` load, `d` delete custom (asks `y/n`), `esc` close |
| `P` | Save current mix as a custom preset |
| `n` / `N` | Drone key next / previous (`C D Eb F G A Bb`, 2 s glide) |
| `f` | Start / pause focus timer |
| `F` | Stop & reset focus timer |
| `g` | Cycle focus length while stopped: `25/5 → 50/10 → custom (if given via flags) → 25/5` |
| `b` | Test bell |
| `z` | Cycle sleep timer `off → 15m → 30m → 45m → 60m → off` (restarts from now; `off` during a fade fades back in over 1 s) |
| `v` | Toggle visualizer |
| `t` | Cycle theme (persisted) |
| `?` | Toggle shortcut sheet |
| `q`, `ctrl+c` | Quit with 200 ms fade (§4.6) |

### 5.3 Mute / solo semantics
- A channel is audible when `!muted && (noSoloActive || soloed)`. Multiple solos are allowed, and mute beats solo.
- Mute and solo are session state. They are not stored in presets, and loading a preset clears them.
- **Save stores what you hear:** inaudible channels are saved at 0.

### 5.4 Save prompt
- Inline input in the status card: `Save as: █`.
- Paste-safe: `msg.Runes` plus bracketed paste (`msg.Paste`).
- Backspace removes one UTF-8 rune. Control characters are dropped.
- Names are 1–32 runes after trimming.
- Errors show inline:
  - A built-in name is reserved.
  - An existing custom name asks `overwrite? y/n`.

### 5.5 Themes & tick rate
- **Themes:** milestone 2 ships 2 themes (`dusk` dark, `paper` light). Milestone 4 adds 4 more (`forest`, `ember`, `slate`, `mist`).
- **Default theme:** `dusk` if `lipgloss.HasDarkBackground()`, else `paper`, unless set by config or `--theme`.
- **Tick rate:** 12 FPS while the visualizer is visible; otherwise 1 FPS aligned to wall-clock second boundaries (enough for countdowns).

---

## 6. Presets, Config & Timers

### 6.1 Built-in presets
Values are **slider positions** on the perceptual taper (§4.2). Unlisted channels are 0. Built-ins don't set a drone key (the current key is kept). Tune by ear with `hush render --preset …`.

| # | Preset | Mix |
|---|---|---|
| `1` | **Deep Work** | Brown 85, Pink 65, Drone 70 |
| `2` | **Rainy Night** | Rain 95, Brown 75, Wind 70 |
| `3` | **Cabin Fire** | Fire 90, Rain 80, Wind 65 |
| `4` | **Midnight Drone** | Drone 90, Brown 75, Wind 60 |
| `5` | **Ocean** | Waves 95, Brown 70, Wind 60 |

### 6.2 Config (`internal/preset`)
- **Path:** `$XDG_CONFIG_HOME/hush/config.json`.
  - If `XDG_CONFIG_HOME` is unset: `~/.config/hush/config.json` on macOS and Linux, `os.UserConfigDir()` on Windows.
  - Dir `0700`, file `0600`. Writes go to a temp file in the same dir followed by an atomic rename.
- **Schema:**
  ```json
  {
    "version": 1,
    "theme": "dusk",
    "master": 75,
    "last_preset": "Rainy Night",
    "presets": [
      { "name": "Late Rain", "key": "D", "levels": { "brown": 70, "pink": 0, "rain": 95, "wind": 60, "waves": 0, "drone": 40, "fire": 0 } }
    ]
  }
  ```
- **Load rules:**
  - Load never writes; a missing file means defaults.
  - Missing channels → 0; levels are clamped to 0–100; unknown fields are ignored; `key` is optional.
  - Unknown `version` > 1 → load what's understood, warn once, and **never write** (read-only for that session).
  - Corrupt JSON → warn and use defaults. Before the first save, move the corrupt file to `config.json.corrupt-<unix>`.
- **Persisted:** theme, master, last preset, custom presets.
- **Preset names:** matched case-insensitively with whitespace collapsed. Built-in names are reserved.

### 6.3 Timers (`internal/timer`)
- **Injectable clock:** `func() time.Time`, so all tests are deterministic.
- **Wall-clock deadlines:** `time.Now().Round(0)` strips the monotonic reading, so time spent with the machine asleep counts as elapsed (consistent across platforms).
- **Focus loop:** `focus → break → focus → …`, with a cycle counter. The bell rings at the end of each focus and each break.
  - `f` pause freezes the remaining time.
  - Pausing *audio* does not pause the timer.
  - If several transitions became due during system sleep, collapse to the current phase and ring once.
- **Sleep:**
  - The fade begins at `deadline − min(15s, duration)`. A deadline that has already passed fades immediately.
  - Once the sleep fade starts, the bell is suppressed.
  - When the fade completes: **headless** exits 0; **TUI** enters `☾ slept` (generators stopped) and `space` resumes with a fresh fade-in and clears the sleep timer.

---

## 7. Testing & Verification

All tests are hardware-free. Spectral and loudness analysis lives in `internal/dsp/analysis`:
- radix-2 FFT + Welch PSD (8192-point Hann, 50% overlap);
- Goertzel;
- BS.1770 K-weighting with coefficients derived for 44.1 kHz;
- Pearson correlation;
- click detector.

### 7.1 DSP tests (`internal/dsp`)
1. **Sanity, per channel at 100%, 20 s render:**
   - no `NaN`/`Inf`;
   - loudness −18 LKFS ±1.5 dB after calibration;
   - sample peak ≤ −1 dBFS.
2. **Spectral shape:**
   - **Pink:** PSD slope between 100 Hz and 5 kHz is −3.0 ±0.75 dB/oct.
   - **Brown:** slope between 80 Hz and 1 kHz is −6.0 ±1.0 dB/oct; the < 15 Hz band sits ≥ 20 dB below the 80–120 Hz band (DC blocked).
   - **Drone, for every key:**
     - Goertzel power at each expected partial is ≥ 30 dB above power midway between adjacent partials.
     - Measured partial frequencies are within 0.1% of the expected ratios.
     - No component at ratio 9/4 (the old D4) above −40 dB re the root.
   - **Rain:** ≥ 80% of energy in 300 Hz–10 kHz.
   - **Bell:** peaks at the 4 partial ratios ±0.5%; level < −60 dB re peak after 10 s.
3. **Motion (proves non-static sound):** computed on a 250 ms RMS envelope.
   - **Waves:** the envelope's autocorrelation peaks at a lag of 6–12 s, and the envelope's p90/p10 is ≥ 6 dB.
   - **Wind:** envelope p90/p10 ≥ 4 dB; the standard deviation of the per-second spectral centroid is ≥ 50 Hz.
4. **Stereo:** for Brown, Pink, and the Rain bed:
   - L/R correlation after a 150 Hz low-pass is ≥ 0.9;
   - full-band L/R correlation is in `[0.2, 0.8]`.
5. **Gain envelopes (the real click test):** inject a constant-DC test generator at 0.25 (below the compressor threshold, calibration bypassed) via a test-only mixer option. Exercise slider nudge, mute/unmute, preset switch, pause/resume, sleep fade, and quit. For each, assert:
   - the output gain trajectory is monotonic;
   - the max per-sample change is ≤ 0.001 for 50 ms ramps (≈ 2× the theoretical maximum step), scaled proportionally for longer ramps;
   - the ramp duration matches §4.4 within ±1 block;
   - the endpoints are exact (fade reaches true 0).
6. **Click detector on real audio:**
   - **Detector:** compute the second difference `d[n] = x[n] − 2x[n−1] + x[n−2]` and its energy in 1 ms windows. Flag a window when its energy exceeds 15× the median of the surrounding ±250 ms.
   - **Self-test:** the detector must flag an injected instant mute on Brown, and flag nothing on 20 s of unmodified Brown, Drone, and Waves.
   - **Event script on Brown + Drone** (smooth, low-HF channels; Rain and Fire have legitimate transients): mute, unmute, 1.5 s crossfade between two Brown + Drone mixes, key change, pause, resume, quit. Zero flags.
7. **Bus:**
   - All 7 channels at 100% with master at 100%: peak < 1.0, and ≤ 1% of samples above the clipper threshold.
   - Every built-in preset at master 100%: ≤ 0.01% of samples above the clipper threshold, and mean compressor gain reduction < 1 dB.
8. **Allocations:** `testing.AllocsPerRun` on `Mixer.Read` must equal 0, with:
   - all channels active;
   - a bell ringing;
   - a key glide in progress;
   - a sleep fade in progress.
9. **Determinism:** same seed → byte-identical output across two mixers.
10. **Long-run oscillator stability:** run the oscillator core for 1e8 steps (≈ 38 min of audio). Phase stays in `[0, 1)` and the frequency measured over the last second is within 0.01 Hz. Skip under `testing.Short()`.
11. **Benchmarks:** `BenchmarkMixerAll`, `BenchmarkMixerPreset`. Report results against the budgets in §1.

### 7.2 Timer & preset tests
- **Timer:**
  - focus → break → focus loop and cycle counter;
  - a bell at each transition;
  - pause/resume preserves remaining time;
  - an overdue system sleep collapses to one transition and one bell;
  - sleep fade start time, including durations < 15 s;
  - bell suppression after the sleep fade starts.
- **Preset**, with isolated `HOME` and `XDG_CONFIG_HOME`:
  - macOS/Linux fallback path;
  - perms `0700`/`0600`;
  - atomic write;
  - Load on a missing file creates nothing;
  - corrupt-file backup on first save;
  - read-only on a future `version`;
  - name validation, reserved names, case-insensitive matching;
  - save-what-you-hear with mutes and solos.

### 7.3 TUI tests
- **Model behaviour:**
  - level nudging, ±1% fine adjustment, master volume;
  - mute/solo semantics (§5.3), `u` clears them;
  - preset switching and the modified-mix `*`;
  - picker load/delete with confirm;
  - `n`/`N` key cycling;
  - theme cycling persisted;
  - paste-safe naming (`msg.Runes`, `msg.Paste`, rune backspace, length limit);
  - `?` toggle.
- **Layout and bindings:**
  - **Binding table:** no duplicate key within any mode.
  - **Footer:** exactly one line at widths 40, 60, 80, and 120; `? help` and `q quit` always present.
  - **Layout:** at 80×24 and 120×30, line count ≤ height and every line's display width ≤ width. This holds with the help sheet, picker, and save prompt open.

### 7.4 Verification gate
1. `go vet ./...`
2. `go test -race -count=1 ./...` (the race detector needs `CGO_ENABLED=1` on Linux)
3. `go build ./cmd/hush`, and the binary is < 12 MB.
4. `go test -bench=Mixer -run=^$ ./internal/dsp`, with results within budget on the dev machine.
5. Run `hush render --preset "<name>" --seconds 30 out/<preset>.wav` for all 5 presets, and `--channel <name>` for all 7 channels. **Hand these WAVs to a human for a listening check**; the agent must not claim sound quality without it.
6. On a machine with audio, `hush --no-tui --preset "Rainy Night" --sleep 5s` exits 0 within 6 s.

---

## 8. Milestones

Build and verify in order. Each milestone must pass the gate items that apply to it before the next one starts.

1. **Engine:**
   - `dsp` (all generators, bus, ramps, mixer) and `dsp/analysis`;
   - `audio` (player + WAV);
   - `hush render`, `--no-tui`, `--list-presets`, built-in presets;
   - all §7.1 tests.
2. **TUI core:**
   - layout, channel sliders, mute/solo, master, pause, built-in presets, footer, help sheet;
   - `dusk` + `paper` themes;
   - §7.3 basics.
3. **Timers & bell:** focus/break loop, `g` lengths, bell, sleep timer in both modes, §7.2 timer tests.
4. **Polish:**
   - custom presets (save prompt, picker, config persistence);
   - visualizer;
   - remaining 4 themes;
   - remaining §7.2/§7.3 tests.
