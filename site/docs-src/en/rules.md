# Rules

A rule gives an Agent work by itself: when something happens (a time, an event, an Agent finishing), the Agent you chose starts the work you wrote down. Rules run on the Hub, so the Hub's machine has to be on.

![The Rules page: each rule as when → where → what, its last run and its next](/img/docs/rules-en.jpg)

## Start from an example {#examples}

**Rules** in the sidebar, then **New rule**. Three examples fill in the rule for you; you only pick the folder or the Agents:

1. **Update dependencies every night at 3 and open a PR**: "Update the dependencies, run the tests, and open a PR if they pass."
2. **When CI fails on main, have an agent fix it**: "CI failed on main. Find the cause in the log, fix it, and open a PR."
3. **When an agent finishes, hand its work to a security review**: "Review the change for security problems before it is merged."

## The three steps {#steps}

A rule is one sentence in three parts, and the editor shows that sentence at its foot as you go.

1. **When it starts**: a time, an event, or an Agent finishing.
2. **Where it works**: an Agent that is there, or a new team in a folder each time (single agent, lead + workers, a set of versions, or a pipeline).
3. **What it does**: start a task, set a goal, hand over the result, or a review.

## When {#when}

| Trigger | Starts when |
|---|---|
| On a schedule | Every day, on weekdays, weekly or every few hours; or **Write a cron expression** |
| New commits on a branch | Someone pushes to it |
| A pull request is opened, CI fails | GitHub says so (checked every 5 minutes) |
| Files change | Files matching the paths change |
| A webhook is called | Something posts to the rule's address with its token |
| Follow a pull request, a branch's CI or a deploy | Until the PR is merged, CI passes, or the deploy check passes |
| An Agent finishes its work | A turn that a person or a rule started ends, or the Agent reports |

A schedule uses this machine's time zone. From the command line it can also say what to do with runs missed while the machine slept: skip them, run once, or run each (at most 5).

## Safety {#safety}

- If the rule's last run is still going, the new one is skipped.
- Work that goes round the same rules 3 times stops ("A → B → A → stop"), and the list says so.
- An Agent's finished work cannot go back to itself, except to be reviewed by another Agent.
- A rule given to an Agent follows the hand-offs: the work goes to whoever sits in that seat now.

**Run now** runs a rule at once, as if its time or event had come. Each rule can be turned off with its switch; **Recent runs** lists what happened, with a link to each conversation.

From the command line: `paddock rule` (see [Command line](cli#work)).
