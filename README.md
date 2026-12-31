# NAS CLI

[![pipeline status](https://github.com/jeremiergz/nas-cli/workflows/Build%20&%20Test%20&%20Release/badge.svg?branch=main)](https://github.com/jeremiergz/nas-cli/actions)
[![license](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](https://github.com/jeremiergz/nas-cli/blob/main/LICENSE)
[![go report](https://goreportcard.com/badge/github.com/jeremiergz/nas-cli)](https://goreportcard.com/report/github.com/jeremiergz/nas-cli)

CLI application for managing my NAS.

<img alt="logo" src="https://github.com/jeremiergz/nas-cli/blob/main/logo.png?raw=true" width="100" />

## Table of Contents

- [NAS CLI](#nas-cli)
  - [Table of Contents](#table-of-contents)
  - [Toolchain](#toolchain)
  - [Development tasks](#development-tasks)
  - [Authors](#authors)
  - [License](#license)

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
