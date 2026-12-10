# The weekly refresh workflow (not switched on)

`catalog.yml` is the GitHub Actions workflow for the weekly catalog refresh. It is kept here, not under `.github/workflows/`, so that it does not run until the maintainer decides to switch it on:

    git mv site/tools/catalog/workflow/catalog.yml .github/workflows/catalog.yml

It also needs the repository setting "Allow GitHub Actions to create and approve pull requests". See `../README.md` for what it does each week.
