# Extensions

![Extensions: the Popular row of skills, and the tabs Official extensions, Skills, MCP and Installed](/img/docs/extensions-en.jpg)

The **Extensions** page adds skills and MCP servers to every agent program. Its four tabs: **Official extensions** are the browser and the team tools Paddock brings, **Skills** and **MCP** are the catalog, **Installed** is what the library already has. Install something once and every program on the Hub that can use it gets it.

## Where the catalog comes from {#catalog}

The catalog is one file on Paddock's website (`https://paddock.ing/catalog/v1.json`). Entries are chosen by GitHub stars, and a person has read every skill's SKILL.md and every MCP server's README: the one-line summary, when it is used, what it needs, the licence and the risk notes come from what was read. The page gives the catalog's date.

The Hub fetches it at most once a day, and keeps the copy in Paddock's data folder. Offline, the page shows that copy and says from which day. The phone's Extensions page asks its Hub, so you can browse and install from the phone too.

**Paddock lists and links; it does not redistribute.** A skill is downloaded from its author's own repository, and an MCP server is started by the program from its own source. Licences and risk notes are the authors': cards mark "Non-commercial only" and "Risk", the detail says what the licence means, and the choice is yours.

## Installing {#install}

- **Skills**: a card's **Install** installs at once, with **Undo** in the toast. A skill with a risk note, a collection of more than five skills and every MCP server open the detail first.
- Installing downloads only the picked skill folders at the commit the catalog pins (a tarball from codeload.github.com: no git, no GitHub API), checks that the SKILL.md names the skill the catalog does, puts it in the library and links it into each program's skills folder. Nothing runs at install. A tarball with a link, a path outside its folder, or more than the size or file limits is refused.
- **Collections**: the detail lists each skill with a box, so you can install just some; each skill's SKILL.md can be read first.
- **SKILL.md preview**: read from raw.githubusercontent.com at the pinned commit and shown as plain text.
- **MCP servers**: the library gets the catalog's pinned start command (or a hosted server's address). The secrets and values it needs are typed in the detail and kept in the library's MCP config like any imported server's, then written into each program's own config; the program starts the server when an agent first uses it. Hosted services that sign in through the vendor with OAuth (Slack, Google, Notion, Linear…) are installed as their address; the program asks you to sign in in the browser the first time, and Paddock does not sign in for you. An entry whose start command could not be checked against the project's README says so in its detail, to read before installing; an entry with no pinned command only links to its repository, to set up by hand.
- "Goes to", "Linked into" and "Written into" in the detail come from a dry run of the Hub's sync: they are the real paths on that machine.

When an install fails the page says why in plain words: offline, the repository is gone, the pinned version is gone, too large, no program on the Hub takes it, or the library already has one by that name from elsewhere.

## Updating and removing {#update}

Under **Installed**, everything installed from the catalog says where it came from: the repository, the commit installed and the licence. When the catalog pins a newer commit, the item shows **Update available**; before updating, the detail lists which files change (added, removed, changed), or for an MCP server the start command before and after, and the update downloads the new commit. Secrets and values typed before are kept.

**Remove** (or **Undo** in the install toast) takes it out of the library and every program.

## The library {#library}

What the Extensions page installs goes into the library, which keeps instructions, skills and MCP servers in one place and writes them into every agent program's own files.

- **Instructions** go in a marked part of each program's instruction file (`CLAUDE.md`, `AGENTS.md`, `QWEN.md`…).
- **MCP servers** go in each program's MCP settings, in that program's format. `${VAR}` references are written the way that program reads them.
- **Skills** are linked into each program's skills folder (on Windows, a marked copy).

**Import** under **Installed** reads MCP servers and skills from where you already have them: the programs' own settings on the Hub, a file, a pasted config, a URL, a folder, a zip or a git repository. Before an imported server that runs as a local command is saved, Paddock starts it once and lists its tools.

- The library syncs by itself when you add, change or remove an item, and when a new program is installed. **Sync now** does it at once.
- Paddock changes and removes only what it wrote itself. A server or skill of the same name that a program already had stays as it is, and the page says so.
- Before every sync, each program file it will change is copied to `backups/library/<time>/` in Paddock's data folder; the last 20 are kept.
- Keys in a server's environment and headers are shown masked; `${VAR}` references are shown as they are.

## Hosting the catalog yourself {#self-host}

The Hub reads the catalog from, in order: the `PADDOCK_CATALOG_URL` environment variable; the address set with `paddock extensions source <URL>` (kept in `extensions.json` in the data folder; `paddock extensions source default` goes back); else the website's. The file is made by `go run ./site/tools/catalog` in the repository; put it at an HTTPS address of your own.

From the command line: `paddock extensions` and `paddock library` (see [Command line](cli#setup)).
