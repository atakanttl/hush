<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/banner.png">
    <img src="docs/assets/banner.gif" width="100%" alt="hush — a moonlit observatory beneath a shooting star">
  </picture>
</p>

<p align="center">
  <strong>Mix ambient sounds and set a focus timer in your terminal.</strong><br>
  Hush generates every sound in real time, from rolling thunder to the crackle of a vinyl record.
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#soundscapes">Soundscapes</a> ·
  <a href="#focus-and-breaks">Focus and breaks</a> ·
  <a href="#controls">Controls</a> ·
  <a href="#command-line">Command line</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="docs/assets/demo.png">
    <img src="docs/assets/demo.gif" width="100%" alt="The Hush mixer turns down the rain, switches from Rainy Night to Cabin Fire and Ocean, then starts a 25-minute focus session beside a lighthouse.">
  </picture>
</p>

## Quick start

With [Go](https://go.dev/dl/) 1.27.5 or newer installed, clone the repo, install `hush`, and open the mixer:

```sh
git clone https://github.com/atakanttl/hush.git
cd hush
go install ./cmd/hush
hush
```

Make sure `$(go env GOPATH)/bin` is on your `PATH`, or build and run it in place with `go build -o hush ./cmd/hush && ./hush`.

Press **`2`** for Rainy Night. Select a sound with `↑` `↓`, adjust its level with `←` `→`, then press `P` to save your mix. Press `?` for help or `q` to quit.

You can also run `go run ./cmd/hush` without installing. Hush uses pure Go to synthesize 44.1 kHz stereo audio. No bundled recordings or CGO required.

## Soundscapes

Press `1`–`9` to crossfade between presets, or press `p` to browse the gallery. Use the arrow keys and `Enter`, or click a thumbnail. At 80×24 and larger, animated artwork sits beside the mixer. Press `Tab` for the full view.

Turn down the rain to clear the streets, or raise the fire to brighten the cabin windows. Mute and solo affect the scene too. Press `D` to let the sky follow your local time from dawn to dusk. Hush remembers this setting.

![Nine presets in keyboard order: 1 Deep Work, 2 Rainy Night, 3 Cabin Fire, 4 Midnight Drone, 5 Ocean, 6 Stormwatch, 7 Porch Light, 8 Side B, 9 Last Ferry.](docs/assets/scenes.png)

<details>
<summary><strong>What’s in each preset?</strong></summary>

| Key | Preset | Channel levels |
| :--: | :-- | :-- |
| `1` | Deep Work | Brown 85%, pink 65%, drone 70% |
| `2` | Rainy Night | Rain 95%, brown 75%, wind 70% |
| `3` | Cabin Fire | Fire 90%, rain 80%, wind 65% |
| `4` | Midnight Drone | Drone 90%, brown 75%, wind 60% |
| `5` | Ocean | Waves 95%, brown 70%, wind 60% |
| `6` | Stormwatch | Rain 88%, thunder 84%, wind 72%, brown 58% |
| `7` | Porch Light | Fire 83%, crickets 74%, wind 62% |
| `8` | Side B | Vinyl 84%, drone 77%, pink 55% |
| `9` | Last Ferry | Waves 86%, rain 68%, wind 57%, drone 75% |

Custom mixes and shallow scene strips use the coastal panorama. The art respects `NO_COLOR`.

</details>

To build your own soundscape, give each channel a level from `0` to `100`. Try a storm heard over an old record:

```sh
./hush --mix "rain:85,thunder:55,vinyl:25" --warmth 1
```

<details>
<summary><strong>All 10 channels and sound settings</strong></summary>

| Channels | Sound |
| :-- | :-- |
| `brown`, `pink` | Deep brown noise and brighter pink noise |
| `rain`, `wind`, `waves` | Rainfall, gusts of wind and ocean swells |
| `fire`, `thunder` | Fireplace crackle and distant, rolling thunder |
| `vinyl`, `crickets` | Turntable hiss and pops, and a chorus of night crickets |
| `drone` | A sustained harmonic tone with an adjustable root note |

Use `--key` to tune the drone. For binaural beats, put on headphones and set `--binaural` to `4`, `7` or `10` Hz. This offsets the drone’s fundamental and octave between the left and right channels. Set it to `0` to turn the effect off.

`--warmth` adjusts the whole mix with a tilt EQ centered at 1 kHz, from bright (`-2`) through flat (`0`) to warm (`2`).

```sh
./hush --mix "brown:75,rain:85,drone:60" --key Eb --binaural 4 --warmth 1
```

</details>

## Focus and breaks

Press `f` to start a 25-minute session. **For 45 minutes**, press `Shift+G`, type `45`, press `Enter`, then press `f`. Enter `45/10` to set a 10-minute break too. You can also click the large clock to edit the timer. Changing the duration during a session restarts the focus countdown.

The controls stay visible throughout focus and breaks. A singing bowl marks each transition, and the scenery warms up and slows down during breaks. Press `Tab` to adjust your mix without stopping the timer.

To work to the sound of rain and spend each five-minute break by the ocean:

```sh
./hush --preset "Rainy Night" --focus 25m --break 5m --break-preset Ocean
```

Hush crossfades back to your work mix when the break ends. For a single countdown instead, use `./hush --preset "Cabin Fire" --sleep 45m` to fade out at bedtime.

<details>
<summary><strong>Notifications, shell hooks and focus history</strong></summary>

`--notify` sends desktop notifications using `osascript` on macOS or `notify-send` on Linux. `--on-transition` runs a shell command asynchronously when a focus period, break or sleep timer ends.

```sh
./hush --focus 25m --break 5m --notify \
  --on-transition 'echo "$HUSH_EVENT cycle=$HUSH_CYCLE phase=$HUSH_PHASE preset=$HUSH_PRESET" >> ~/focus.log'
```

Hush stores presets and preferences in `$XDG_CONFIG_HOME/hush/config.json` (default `~/.config/hush/config.json`). It records completed focus cycles and minutes per day in `stats.json` alongside that file.

</details>

## Controls

Click a channel to select it, drag a slider to set its level, or scroll over the mixer to adjust the selected channel. Click a preset number to switch mixes.

<details>
<summary><strong>Keyboard shortcuts</strong></summary>

| Mixer | Action |
| :-- | :-- |
| `↑` `↓` or `k` `j` | Select a channel |
| `←` `→` or `h` `l` | Adjust the selected level by 5% (`H` `L` for 1%) |
| `-` `+` or `[` `]` | Adjust master volume by 5% (`=` also raises it) |
| `m` / `s` / `u` | Mute / solo / clear all mutes and solos |
| `U` or `Ctrl+Z` | Undo a mix, preset, mute or solo change (up to 32 steps) |
| `Space` | Pause or resume with a short fade |
| `1`–`9` | Crossfade to a preset over 1.5 seconds |
| `p` / `P` | Open the preset picker / save the audible mix |
| `Enter` / `d` | Load a preset / delete a custom preset in the picker |
| `c` | Copy a shareable `--mix` value in terminals that support OSC 52 |
| `n` / `N` | Change the drone key with a two-second glide |
| `B` | Cycle binaural beats: off, 4, 7 or 10 Hz |
| `w` / `W` | Make the mix warmer / brighter |

| Timers and display | Action |
| :-- | :-- |
| `f` / `F` | Start, pause or resume focus / stop and reset |
| `g` / `G` | Cycle lengths while stopped / enter a custom duration such as `45/10` |
| `b` | Ring the focus bell |
| `z` | Cycle the sleep timer: off, 15, 30, 45 or 60 minutes |
| `v` / `a` | Toggle the level visualizer / animated scene |
| `Tab` / `Esc` | Toggle the full scene / return to the mixer |
| `t` | Cycle color themes |
| `D` | Toggle day/night lighting based on local time |
| `?` | Show or hide shortcuts |
| `q` or `Ctrl+C` | Fade out and quit |

</details>

## Command line

Run Hush without the interface, control a running session from another terminal, or export audio without opening a sound device.

```sh
./hush --list-presets
./hush --no-tui --preset "Last Ferry" --sleep 30m
```

<details>
<summary><strong>Playback flags</strong></summary>

| Flag | Description |
| :-- | :-- |
| `--preset <name>` | Start with a saved or built-in preset. Defaults to the last preset, then Deep Work. Names are case-insensitive. |
| `--mix <spec>` | Set channel levels, e.g. `brown:85,rain:95,thunder:60`. Overrides `--preset`. |
| `--volume <0-100>` | Set master volume. Defaults to the saved value or 75. |
| `--focus <duration>` | Start a focus session immediately. |
| `--break <duration>` | Set the break length (default `5m`). |
| `--break-preset <name>` | Switch to this preset during breaks. |
| `--sleep <duration>` | Fade out over the final 15 seconds or the entire duration if shorter. |
| `--key <note>` | Set the drone root to `C`, `D`, `Eb`, `F`, `G`, `A` or `Bb`. Defaults to the preset key or `C`. |
| `--binaural <Hz>` | Set the drone split to `4`, `7`, `10` or `0` (off, default). |
| `--warmth <step>` | Adjust the tone from `-2` to `2` (default `0`). |
| `--notify` | Send desktop notifications on timer transitions. |
| `--on-transition <cmd>` | Run a shell command on timer transitions. |
| `--socket <path>` | Choose a Unix socket for remote control. |
| `--no-socket` | Disable remote control. |
| `--no-tui` | Play without the interface. Automatic when stdout is not a terminal. |
| `--list-presets` | List built-in and saved presets, then exit without opening audio. |
| `--theme <name>` | Choose `dusk`, `paper`, `forest`, `ember`, `slate` or `mist`. Defaults to the saved theme or automatic selection. |
| `--day-night` | Enable local-time lighting for this session. Use `--day-night=false` to override a saved preference. |
| `-h`, `--help` | Show usage. |

Durations accept Go syntax (`25m`, `1h30m`, `5s`) or a whole number of minutes. Use a positive duration up to 24 hours.

</details>

<details>
<summary><strong>Remote control with <code>hush ctl</code></strong></summary>

From another terminal, a hotkey or a status bar, send commands to either an interactive or a headless session:

```sh
./hush ctl status
./hush ctl --json status
./hush ctl toggle                 # or pause / resume
./hush ctl vol 80
./hush ctl vol -10
./hush ctl preset "Rainy Night"
./hush ctl set thunder 60
./hush ctl mix "brown:80,rain:90,crickets:35"
./hush ctl key Eb
./hush ctl binaural 7
./hush ctl warmth 1
./hush ctl bell
./hush ctl focus start            # or pause / stop
./hush ctl sleep 30m              # or off
./hush ctl quit
```

The default socket is `$XDG_RUNTIME_DIR/hush.sock` or `hush-<uid>.sock` in the system temporary directory. For a custom location, pass the same `--socket <path>` to `./hush` and `./hush ctl`.

</details>

<details>
<summary><strong>WAV export with <code>hush render</code></strong></summary>

The offline renderer uses the same mixer as live playback. It writes deterministic 32-bit float stereo WAV files at 44.1 kHz. Choose a preset, supply a mix or repeat `--channel` to isolate sounds at full level.

```sh
./hush render --preset "Rainy Night" --seconds 30 rainy-night.wav
./hush render --mix "rain:90,thunder:55,drone:60" --warmth 1 --binaural 4 storm.wav
./hush render --channel thunder --seconds 10 thunder.wav
./hush render --channel drone --channel wind --key Eb --seed 42 drone-wind.wav
```

The defaults are 30 seconds, seed `1` and volume `100`. Run `./hush render --help` for all options.

</details>

<details>
<summary><strong>Development</strong></summary>

```sh
make build           # Build ./hush
make vet             # Run go vet
make test            # Run tests with the race detector
make bench           # Benchmark the mixer
make render-samples  # Render all 9 presets and 10 channels to out/
```

</details>

## License

[MIT](LICENSE)
