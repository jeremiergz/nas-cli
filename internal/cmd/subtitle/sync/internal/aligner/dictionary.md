# Dictionary

`dictionary.tsv.gz` maps English words to their French translations, one English word per line, followed by a tab and
its translations separated by spaces.

It is made from the single words of the English-French and French-English dictionaries of
[WikDict](https://www.wikdict.com), downloaded from <https://download.wikdict.com/dictionaries/tei/recommended/> in
December 2026. WikDict is itself made from [Wiktionary](https://www.wiktionary.org).

It is kept in the repository because it is needed to build the project. To update it, run `go generate` in
this directory.

Unlike the rest of this project, this file is licensed under the
[Creative Commons Attribution-ShareAlike 4.0 License](https://creativecommons.org/licenses/by-sa/4.0/).
