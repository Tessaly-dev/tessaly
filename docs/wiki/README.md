# Wiki pages

This folder holds the pages for the [GitHub wiki](https://github.com/tessaly-dev/tessaly/wiki). The repo is the source of truth. The wiki is a published copy.

The wiki is for developers and contributors. Pages for people who use Tessaly belong in the user docs at [tessaly.dev/docs](https://tessaly.dev/docs/), whose source is in [tessaly-dev/tessaly.dev](https://github.com/tessaly-dev/tessaly.dev).

## Keeping the wiki in sync

1. Edit pages here, never in the wiki web editor. Changes go through a pull request like code.
2. Change a page here in the same pull request that changes the behaviour, config, API or dev setup it describes. Add a page when a feature lands, not before. The PR template asks about this.
3. The [Wiki workflow](../../.github/workflows/wiki.yml) pushes this folder to the wiki on every merge to `main` that touches it. It mirrors the folder, so a page deleted here leaves the wiki too, and any edit made in the wiki web editor is overwritten. Only that job gets `contents: write`. A maintainer can also run it by hand from the Actions tab.
4. If the workflow fails, a maintainer copies the pages by hand:

   ```sh
   git clone https://github.com/tessaly-dev/tessaly.wiki.git
   cp docs/wiki/*.md tessaly.wiki/
   rm tessaly.wiki/README.md
   cd tessaly.wiki && git add -A && git commit -s -m "docs: sync wiki from main" && git push
   ```

5. At each release, maintainers read the wiki for stale pages and open issues for them.

## File names

GitHub wiki pages take their title from the file name: `Dev-setup.md` becomes "Dev setup". `Home.md` is the start page and `_Sidebar.md` is the menu. Link between pages with the name and no extension, for example `[Dev setup](Dev-setup)`.

This README is not a wiki page and is not copied.
