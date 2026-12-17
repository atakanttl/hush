# hush

A minimal terminal ambient soundscape & focus mixer written in Go. Every sound — brown noise, pink noise, rain, wind, ocean waves, harmonic drone, fireplace crackle, distant thunder, vinyl crackle, night crickets, and a singing-bowl focus bell — is synthesized procedurally in real time at 44.1 kHz stereo with zero bundled audio files and no CGO required.

## Install & Build

```sh
make build
./hush
```

Or run directly:

```sh
go run ./cmd/hush
```

## Usage

```text
hush [flags]                                  # Interactive TUI mixer
hush --no-tui --preset "Rainy Night"          # Headless playback (background / tmux)
hush --list-presets                           # Print built-in + saved presets and exit
hush ctl [ctl-flags] <cmd> [args...]          # Control a running hush instance
hush render [render-flags] <out.wav>          # Offline render to 32-bit float WAV
```

### CLI Flags

| Flag | Default | Description |
|---|---|---|
| `--preset <name>` | config `last_preset`, else `Deep Work` | Starting preset (case-insensitive, whitespace collapsed) |
| `--mix <spec>` | `""` | Ad-hoc mix string (e.g. `brown:85,rain:95,thunder:60`; overrides `--preset`) |
| `--break-preset <name>` | `""` | Preset to automatically crossfade to during focus breaks, returning to your focus mix afterward |
| `--volume <0-100>` | config `master`, else `75` | Initial master volume |
| `--focus <dur>` | `""` | Start focus timer immediately (`25m`, `1h30m`, or bare minutes like `25`) |
| `--break <dur>` | `5m` | Break duration after each focus period |
| `--sleep <dur>` | `""` | Fade out over the final `min(15s, dur)` then stop |
| `--key <note>` | preset key, else `C` | Drone root key: `C`, `D`, `Eb`, `F`, `G`, `A`, `Bb` |
| `--binaural <0\|4\|7\|10>` | `0` | Drone binaural beat split in Hz (`0` off, `4` theta, `7` theta-alpha, `10` alpha; headphones recommended) |
| `--warmth <-2..+2>` | `0` | Master warmth tilt filter (`-2` bright/crisp .. `0` flat .. `+2` warm/dark) |
| `--notify` | `false` | Send native desktop notifications on timer transitions (`osascript` on macOS, `notify-send` on Linux) |
| `--on-transition <cmd>` | `""` | Shell command hook run asynchronously on timer transitions (`HUSH_EVENT`, `HUSH_PHASE`, `HUSH_CYCLE`, `HUSH_PRESET`) |
| `--socket <path>` | `$XDG_RUNTIME_DIR/hush.sock` or `/tmp/hush-<uid>.sock` | Unix domain socket path for `hush ctl` |
| `--no-socket` | `false` | Disable the remote control Unix socket |
| `--no-tui` | `false` | Run headless without TUI (also automatic when stdout is not a TTY) |
| `--list-presets` | `false` | List built-in and saved presets and exit without opening audio |
| `--theme <name>` | config, else auto | TUI theme: `dusk`, `paper`, `forest`, `ember`, `slate`, `mist` |
| `-h`, `--help` | | Print usage |

Durations accept Go duration syntax (`25m`, `1h30m`, `5s`) or a bare integer representing minutes, and must be `> 0` and `<= 24h`.

## Channels (10 Procedural Generators)

`brown` · `pink` · `rain` · `wind` · `waves` · `drone` · `fire` · `thunder` · `vinyl` · `crickets`

- **Thunder**: Distant low-rumble rolling thunder swells with organic stereo width.
- **Vinyl**: Subtle warm turntable surface hiss with realistic stochastic dust pops and crackles.
- **Crickets**: Nighttime chorus of harmonic cricket chirps with slow spatial drift.
- **Drone Binaural Mode**: Splits the Drone fundamental and octave slightly across L/R (`4 Hz`, `7 Hz`, or `10 Hz`) with smooth frequency glides.
- **Master Warmth Tilt**: 1st-order tilt EQ centered at 1 kHz (`-2` crisp/bright through `+2` warm/dark) applied smoothly on the master bus.

## Built-in Presets

| # | Preset | Mix |
|---|---|---|
| `1` | **Deep Work** | Brown 85%, Pink 65%, Drone 70% |
| `2` | **Rainy Night** | Rain 95%, Brown 75%, Wind 70% |
| `3` | **Cabin Fire** | Fire 90%, Rain 80%, Wind 65% |
| `4` | **Midnight Drone** | Drone 90%, Brown 75%, Wind 60% |
| `5` | **Ocean** | Waves 95%, Brown 70%, Wind 60% |
| `6` | **Stormwatch** | Rain 88%, Thunder 84%, Wind 72%, Brown 58% |
| `7` | **Porch Light** | Fire 83%, Crickets 74%, Wind 62% |
| `8` | **Side B** | Vinyl 84%, Drone 77%, Pink 55% |
| `9` | **Last Ferry** | Waves 86%, Drone 75%, Rain 68%, Wind 57% |

Custom presets and preferences are stored in `$XDG_CONFIG_HOME/hush/config.json` (default `~/.config/hush/config.json`). Completed focus cycles and minutes are tracked per day in `stats.json` alongside `config.json`.

## Animated scenes

Each built-in preset has its own pixel art. Switch with `1`–`9` or the `p` picker. At 100 columns or wider the scene sits beside the mixer; press `Tab` for a full view on smaller screens. Starting focus also opens the full view. Custom mixes and shallow strips use the coastal panorama. The art respects `NO_COLOR`.

## Keybindings & Mouse Support

| Key | Action |
|---|---|
| `↑`/`↓`, `k`/`j` | Select channel |
| `←`/`→`, `h`/`l` | Adjust selected channel ±5% (`H`/`L`: ±1%) |
| `-` / `+` (`=`), `[` / `]` | Adjust master volume ±5% |
| `m` / `s` | Toggle mute / solo on selected channel |
| `u` | Clear all mutes and solos |
| `U`, `ctrl+z` | Undo last mix / preset / mute-solo change (up to 32 steps) |
| `space` | Pause / resume (300 ms fade) |
| `1`–`9` | Load built-in preset (1.5 s crossfade) |
| `p` | Open preset picker (`enter` load, `d` delete custom, `esc` close) |
| `P` | Save current audible mix as a custom preset |
| `c` | Copy shareable `--mix` string to clipboard (OSC 52) |
| `n` / `N` | Cycle drone key next / previous (2 s glide) |
| `B` | Cycle Drone binaural beat (`off → 4 → 7 → 10 Hz`) |
| `w` / `W` | Adjust master warmth tilt (`-2` .. `+2`) |
| `f` / `F` | Start or pause focus timer / stop & reset focus timer |
| `g` | Cycle focus length while stopped (`25/5`, `50/10`, custom) |
| `b` | Ring test bell |
| `z` | Cycle sleep timer (`off → 15m → 30m → 45m → 60m → off`) |
| `v` | Toggle level visualizer |
| `a` | Show or hide the scene |
| `Tab` / `Esc` | Toggle full scene / return to the mixer |
| `t` | Cycle color theme |
| `?` | Toggle shortcut help sheet |
| `q`, `ctrl+c` | Quit with 200 ms fade |

**Mouse support**: Click any channel row to select it, click or drag along a channel slider to set its level directly, scroll wheel up/down over the mixer to nudge the selected channel ±5%, and click built-in preset pills in the status bar to crossfade presets.

## Focus Workflow Examples

```sh
# Focus session with automatic break soundscape, desktop notifications, and hook script
hush --preset "Deep Work" --break-preset "Ocean" --focus 25m --break 5m \
     --notify --on-transition 'echo "$HUSH_EVENT cycle=$HUSH_CYCLE preset=$HUSH_PRESET" >> ~/focus.log'

# Launch directly into a shareable ad-hoc mix with warm tilt and 4 Hz binaural drone
hush --mix "brown:75,rain:85,thunder:55,vinyl:25,drone:60" --binaural 4 --warmth 1
```

## Remote Control (`hush ctl`)

Both interactive TUI and headless (`--no-tui`) sessions expose a local Unix domain socket (unless `--no-socket` is set) so status bars, window manager hotkeys, and scripts can inspect or control playback:

```sh
# Inspect live status (human-readable or JSON for waybar/tmux/jq)
hush ctl status
hush ctl --json status

# Playback, volume, presets, and channels
hush ctl toggle
hush ctl pause
hush ctl resume
hush ctl vol 80
hush ctl vol -10
hush ctl preset "Rainy Night"
hush ctl set thunder 60
hush ctl mix "brown:80,rain:90,crickets:35"

# Drone key, binaural beat, master warmth, bell, timers, and quit
hush ctl key Eb
hush ctl binaural 7
hush ctl warmth 1
hush ctl bell
hush ctl focus start
hush ctl sleep 30m
hush ctl quit
```

Use `--socket <path>` on both `hush` and `hush ctl` to target a custom socket path.

## Offline Rendering (`hush render`)

`hush render` renders through the exact same real-time DSP mixer without opening an audio device and writes a deterministic 32-bit IEEE float WAV (44.1 kHz, stereo):

```sh
# Render 30 seconds of a preset
hush render --preset "Rainy Night" --seconds 30 out/rainy-night.wav

# Render an ad-hoc mix with binaural drone and warm tilt
hush render --mix "brown:80,rain:90,thunder:55,drone:65" --binaural 4 --warmth 1 --seconds 30 out/storm.wav

# Render a solo channel at 100%
hush render --channel thunder --seconds 30 out/thunder.wav

# Combine multiple solo channels with a custom key and seed
hush render --channel drone --channel wind --key Eb --seed 42 --seconds 60 out/drone-wind.wav

# Render all 5 presets and all 10 channels into out/
make render-samples
```

## Development

```sh
make vet
make test
make bench
```

## License

MIT — see [LICENSE](LICENSE).
