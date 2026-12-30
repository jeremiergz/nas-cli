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

## Development tasks

Run `mise install` to install the configured Go and golangci-lint versions. Use
`mise run` or `mise run default` to build the CLI; `mise run build-all` builds all
supported platforms; `mise run clean` removes
build and coverage output; `mise run lint` runs golangci-lint; `mise run test`,
`mise run coverage`, and
`mise run coverage-html` run tests and generate coverage output; `mise run release`
creates and pushes the next release tag after confirmation, and requires a clean
`main` that is not behind `origin/main`.

## Authors

- [**Jeremie Rodriguez**](https://github.com/jeremiergz) &lt;[contact@jeremierodriguez.com](mailto:contact@jeremierodriguez.com)&gt; - Main developer

## License

This project is licensed under the Apache License 2.0 - see the [LICENSE](https://github.com/jeremiergz/nas-cli/blob/main/LICENSE) file for details.
