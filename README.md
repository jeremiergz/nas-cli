# NAS CLI

[![pipeline status](https://github.com/jeremiergz/nas-cli/workflows/Build%20&%20Test%20&%20Release/badge.svg?branch=main)](https://github.com/jeremiergz/nas-cli/actions)
[![license](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](https://github.com/jeremiergz/nas-cli/blob/main/LICENSE)
[![go report](https://goreportcard.com/badge/github.com/jeremiergz/nas-cli)](https://goreportcard.com/report/github.com/jeremiergz/nas-cli)

CLI application for managing my NAS.

<img alt="logo" src="https://github.com/jeremiergz/nas-cli/blob/main/logo.png?raw=true" width="100" />

## Table of Contents

- [NAS CLI](#nas-cli)
  - [Table of Contents](#table-of-contents)
  - [Commands](#commands)
  - [Requirements](#requirements)
  - [Configuration](#configuration)
  - [Toolchain](#toolchain)
  - [Development tasks](#development-tasks)
  - [Authors](#authors)
  - [License](#license)

## Commands

| Command                | Description                                                                       |
| ---------------------- | --------------------------------------------------------------------------------- |
| `nas file format`      | Rename movies to `Name (Year).mkv` and episodes to `Name - S01E01.mkv`            |
| `nas file clean`       | Convert videos to MKV, normalize their tracks and remove image subtitles          |
| `nas subtitle extract` | Save the subtitles of MKV files as `.srt` files                                   |
| `nas subtitle clean`   | Remove sound descriptions, speaker names, lyrics and formatting from `.srt` files |
| `nas subtitle sync`    | Synchronize `.srt` files with the audio or the subtitles of their video           |
| `nas subtitle merge`   | Merge `.srt` files into their video, as an MKV file                               |
| `nas library upload`   | Upload movies, TV shows and animes to the NAS, with their images                  |
| `nas library list`     | List what is on the NAS, and which images are missing                             |
| `nas library match`    | Save the IDs that Plex found in `.plexmatch` files                                |
| `nas library missing`  | List aired episodes that are not in Plex                                          |
| `nas config`           | Read and change the configuration                                                 |
| `nas completion`       | Generate completion scripts for Bash and Zsh                                      |

Run any of them with `--help` for details and examples. Those that change files show what they will do and ask for a
confirmation, unless `--yes` is set. Most of them also have a `--dry-run` flag.

For example, to prepare the episodes of a show and upload them:

```sh
nas file format shows ~/Downloads
nas subtitle sync ~/Downloads
nas subtitle merge --clean ~/Downloads
nas file clean ~/Downloads
nas library upload tvshows ~/Downloads
```

The `subtitle` commands keep the files that they replace next to them, as `_<name>.bak`. `file clean` changes MKV files
in place, without a backup.

## Requirements

Icons need a [Nerd Font](https://www.nerdfonts.com) in the terminal. Some commands also need other tools:

- [MKVToolNix](https://mkvtoolnix.download) - _`file clean`, `subtitle extract` and `subtitle merge`_
- [FFmpeg](https://ffmpeg.org) - _`subtitle extract` and `subtitle sync`_
- [whisper.cpp](https://github.com/ggml-org/whisper.cpp) - _`subtitle sync`, to match subtitles against audio_
- [Rsync](https://rsync.samba.org) and [ExifTool](https://exiftool.org) - _`library upload`_

## Configuration

Entries are saved in `~/.nascliconfig`. Run `nas config list` to see them all. These are the main ones for the `library`
commands:

```sh
nas config set nas.fqdn nas.local
nas config set ssh.user media
nas config set scp.dest.moviespaths /mnt/tank/Movies "/mnt/backup/Other Movies"
nas config set scp.dest.tvshowspaths /mnt/tank/Shows
nas config set plex.api.url https://nas.local:32400
nas config set plex.api.token <token>
nas config set tmdb.api.key <key>
```

## Toolchain

- [golang](https://go.dev) `>=1.27` - _programming language_
- [mise](https://mise.jdx.dev) - _tool and task runner_
- [golangci-lint](https://golangci-lint.run) - _linter, installed by mise_
- [hk](https://hk.jdx.dev) - _Git hook manager, installed by mise_

## Development tasks

Run `mise install` to install the configured Go, golangci-lint and hk versions. Use
`mise run` or `mise run default` to build the CLI; `mise run build-all` builds all
supported platforms; `mise run clean` removes
build and coverage output; `mise run generate` updates generated files, which downloads
the latest dictionary data; `mise run lint` runs golangci-lint; `mise run test`,
`mise run coverage`, and
`mise run coverage-html` run tests and generate coverage output; `mise run release`
creates and pushes the next release tag after confirmation, and requires a clean
`main` that is not behind `origin/main`.

`mise install` also installs a Git pre-commit hook, configured in [hk.pkl](hk.pkl). It
checks staged files for whitespace errors, merge conflict markers and private keys, and
runs `gofmt`, `go mod tidy`, the linter and the tests when Go files change. It only
reports problems: run `mise x -- hk fix` to apply the available fixes, and
`mise x -- hk check --all` to run the same checks on the whole repository.

## Authors

- [**Jeremie Rodriguez**](https://github.com/jeremiergz) - Main developer

## License

This project is licensed under the Apache License 2.0 - see the [LICENSE](https://github.com/jeremiergz/nas-cli/blob/main/LICENSE) file for details.

The French/English dictionary is made from [WikDict](https://www.wikdict.com) and [Wiktionary](https://www.wiktionary.org) data, under [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/).
