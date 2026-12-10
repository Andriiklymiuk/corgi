const unsplitSet = /\bset\s+--\s+"?\$(?!\{=)[A-Za-z_]\w*/
const bashPipeStatus = /\$\{?PIPESTATUS\b/
const rmCorgiTree = /\brm\s+-(?:[a-zA-Z]*r[a-zA-Z]*f|[a-zA-Z]*f[a-zA-Z]*r)[a-zA-Z]*\s+[^;&|]*\/tmp\/corgi-(?:wt|review)\b/

const searchesEverything = new RegExp(String.raw`(?:^|[;&|(]\s*|\s)(?:find\s+(?:-[HLP]\s+)*|(?:grep|egrep)\s+(?:[^;&|\n]*\s)?-[a-zA-Z]*[rR][a-zA-Z]*\s+(?:[^;&|\n]*\s)?|rg\s+(?:[^;&|\n]*\s)?)(?:~|\$HOME|\$\{HOME\}|/Users(?:/[^\s/;&|]+)?|/)/?(?=\s|$|[;&|)])`)
const shallow = /-maxdepth\s+[0-2]\b/

const postsComment = /\b(?:gh\s+(?:pr|issue)\s+(?:comment|review)|gh\s+api\b[^\n]*comments|glab\s+(?:mr|issue)\s+note|corgi\s+agent\s+watch\s+(?:pr\s+)?comment)\b/
const correctionOnTop = /\b(?:ignore|disregard)\s+my\s+(?:(?:last|earlier|previous|above)\s+)?(?:comment|message|reply|note)s?\b|(?:^|["'\n])\s*correction\s*[:-]|\bmy\s+(?:last|earlier|previous)\s+(?:comment|message|reply|note)\s+was\s+wrong\b/i

const heredocBody = /<<-?\s*(['"]?)(\w+)\1([^\n]*)\n[\s\S]*?\n\s*\2[ \t]*(?=\n|$)/g
const singleQuoted = /'[^']*'/g

export function shellOnly(command: string): string {
  return command.replace(heredocBody, '<<$2$3').replace(singleQuoted, "''")
}

const correctionFix = 'A correction on top leaves the wrong comment standing. Edit it into the true answer, or delete it: ' +
  '`gh api -X PATCH repos/<repo>/issues/comments/<id> -f body=...`, `glab api -X PUT projects/<id>/merge_requests/<n>/notes/<note> -f body=...`, ' +
  'or the tracker tool that updates or deletes a comment. Someone replied to it: edit, do not delete.'

// A tracker's own tool posts comments too (mcp__<server>__save_comment).
export function mcpCommentRefusal(tool: string, input: unknown): string | undefined {
  if (!tool.startsWith('mcp__')) {
    return undefined
  }
  const name = tool.split('__').pop() ?? ''
  const writes = /save|create|add|post|reply/i.test(name) && /comment|note|reply/i.test(name) && !/list|get|delete/i.test(name)
  return writes && correctionOnTop.test(JSON.stringify(input)) ? correctionFix : undefined
}

export function refusal(raw: string): string | undefined {
  if (postsComment.test(raw) && correctionOnTop.test(raw)) {
    return correctionFix
  }
  const command = shellOnly(raw)
  if (unsplitSet.test(command)) {
    return 'zsh does not split `$var` in `set -- $var`, so the second word arrives empty. ' +
      'Use `read -r repo n <<< "$pair"` (bash and zsh), or loop over `repo:n` and take `${p%%:*}` / `${p##*:}`.'
  }
  if (bashPipeStatus.test(command)) {
    return '`$PIPESTATUS` is blank in zsh, so the check reads nothing and passes. ' +
      'Use `$pipestatus[1]` here, or run the script with `bash`.'
  }
  for (const segment of command.split(/[;&|]+/)) {
    if (searchesEverything.test(` ${segment.trim()}`) && !shallow.test(segment)) {
      return 'Searching the whole home folder or / walks into other apps\' private folders: macOS blocks it, warns the person, and it takes minutes. ' +
        'Search where the thing lives: the repository, `~/.claude*/projects` for transcripts, the skill\'s base directory for its files, ' +
        'or ask corgi (`corgi context --json`, `corgi agent history`). A shallow look at ~ (`-maxdepth 2`) is fine.'
    }
  }
  if (rmCorgiTree.test(command)) {
    return '`rm -rf` is refused in a hardened workspace. Take a fresh path instead: ' +
      '`W=/tmp/corgi-wt/<id>; [ -e "$W" ] && W="$W-$(date +%s)"`, and `git -C <repo> worktree remove "$W"` (no --force) when done.'
  }
  return undefined
}

const flagGlob = /(?<=\s)(--[A-Za-z][\w-]*=)([^\s'"`$;&|(){}<>]*[*?[][^\s'"`$;&|(){}<>]*)(?=[\s;&|)]|$)/g

const echoEquals = /\b(?:echo|printf)\b[^;&|\n]*/g
const equalsWord = /(?<=\s)=[^\s'"`$;&|(){}<>]*(?=\s|$)/g

function bareMask(command: string): boolean[] {
  const bare: boolean[] = []
  let quote = ''
  for (let i = 0; i < command.length; i++) {
    const c = command[i]
    bare.push(quote === '')
    if (c === '\\' && quote !== "'") {
      bare.push(false)
      i++
    } else if (quote === '' && (c === "'" || c === '"')) {
      quote = c
    } else if (c === quote) {
      quote = ''
    }
  }
  return bare
}

export function quoteFlagGlobs(command: string): string {
  if (command.includes('<<')) {
    return command
  }
  const bare = bareMask(command)
  return command.replace(flagGlob, (word, flag: string, glob: string, at: number) =>
    bare[at] ? `${flag}'${glob}'` : word)
}

// zsh reads a word starting with `=` as a command lookup: `echo ====` dies with "==== not found".
export function quoteEchoEquals(command: string): string {
  if (command.includes('<<')) {
    return command
  }
  const bare = bareMask(command)
  return command.replace(echoEquals, (part, start: number) =>
    part.replace(equalsWord, (word, at: number) => (bare[start + at] ? `'${word}'` : word)))
}

export function mcpHint(tool: string, text: string): string | undefined {
  if (!tool.startsWith('mcp__')) {
    return undefined
  }
  const name = tool.split('__').pop() ?? ''
  if (/sprint which has not been completed/i.test(text)) {
    return 'The sprint is closed. Anything else this call did is done, as its message says: do not send it again with the same sprint. ' +
      'Find the open sprint, or leave the sprint out.'
  }
  if (/query|logs?|search|traces?|metrics?|dataprime|sql/i.test(name) && /timed out|timeout|deadline exceeded/i.test(text)) {
    return 'The query timed out. Narrow it before the next call: a shorter time range (15 minutes), one service or index, a limit, ' +
      'then widen step by step. Sending the same query again times out again.'
  }
  return undefined
}

const refusedLine = /Permission to use Bash with command[\s\S]*has been denied|Permission for this command was denied/
const removes = /\brm\s+-[a-zA-Z]*[rf]/
const envFile = /(?:^|[\s/'"=])\.env(?:\.[\w-]+)*(?=$|[\s'";|&)])/

export function refusedHint(command: string, text: string): string | undefined {
  if (!refusedLine.test(text)) {
    return undefined
  }
  const shell = shellOnly(command)
  if (removes.test(shell)) {
    return 'The `rm` in this line got the whole line refused, so nothing in it ran. Send the rest without it. ' +
      'For a scratch folder or a clone, take a fresh path instead of clearing the old one: `[ -e "$D" ] && D="$D-$(date +%s)"`.'
  }
  if (envFile.test(command)) {
    return 'A word that touches a `.env` file got the whole line refused, so nothing in it ran. Send the rest without it. ' +
      'For the names of the variables and where each comes from: `corgi env <service>` (values masked), or `.env.example`.'
  }
  return undefined
}

const slashCode = /\.(?:go|tsx?|jsx?|mjs|cjs|swift|kts?|java|rs|c|h|cc|cpp|mm?|cs|dart)$/
const hashCode = /\.(?:py|rb|sh|ya?ml|tf|toml)$|(?:^|\/)(?:Makefile|Dockerfile)$/
const slashComment = /^\s*(?:\/\/+|\/\*+)\s?\S/
const hashComment = /^\s*#(?!!)\s?\S/
const directive = /^\s*(?:\/\/+|\/\*+|#)\s?(?:go:|\+build|nolint|eslint|@ts-|prettier|biome|swiftlint|MARK:|rubocop|shellcheck|noqa|type:|pylint|frozen_string_literal|istanbul|c8 |v8 |Copyright|SPDX)/
const scriptEdit = /\b(?:python3?|ruby|perl)\b[^\n]*<<-?\s*['"]?(\w+)['"]?[^\n]*\n([\s\S]*?)\n\s*\1[ \t]*(?:\n|$)/
const quotedPath = /['"`]([^'"`\s]+)['"`]/g

function commentsIn(lines: string[], slash: boolean, hash: boolean): string[] {
  return lines.filter(l => ((slash && slashComment.test(l)) || (hash && hashComment.test(l))) && !directive.test(l)).map(l => l.trim())
}

function insideTripleQuotes(lines: string[]): string[] {
  const inside: string[] = []
  let open = false
  for (const line of lines) {
    const parts = line.split(/'''|"""/)
    parts.forEach((part, i) => {
      if (open) {
        inside.push(part)
      }
      if (i < parts.length - 1) {
        open = !open
      }
    })
  }
  return inside
}

export function addedComments(tool: string, input: unknown): string[] {
  const given = (input ?? {}) as { file_path?: unknown; old_string?: unknown; new_string?: unknown; command?: unknown }
  if (tool === 'Edit' && typeof given.file_path === 'string' && typeof given.new_string === 'string') {
    const slash = slashCode.test(given.file_path)
    const hash = hashCode.test(given.file_path)
    const before = new Set(commentsIn(String(given.old_string ?? '').split('\n'), slash, hash))
    return commentsIn(given.new_string.split('\n'), slash, hash).filter(l => !before.has(l))
  }
  if (tool !== 'Bash' || typeof given.command !== 'string') {
    return []
  }
  const script = scriptEdit.exec(given.command)
  if (script === null) {
    return []
  }
  const body = script[2] ?? ''
  const paths = [...body.matchAll(quotedPath)].map(m => m[1] ?? '')
  const lines = body.split('\n')
  const found = [
    ...(paths.some(f => slashCode.test(f)) ? commentsIn(lines, true, false) : []),
    ...(paths.some(f => hashCode.test(f)) ? commentsIn(insideTripleQuotes(lines), false, true) : []),
  ]
  return found.filter(l => found.indexOf(l) === found.lastIndexOf(l))
}

export function commentHint(tool: string, input: unknown): string | undefined {
  const added = addedComments(tool, input)
  if (added.length === 0) {
    return undefined
  }
  const shown = added.slice(0, 2).map(l => `\`${l.length > 70 ? `${l.slice(0, 70)}…` : l}\``).join(', ')
  return `Comment lines in this edit: ${shown}${added.length > 2 ? ` and ${added.length - 2} more` : ''}. ` +
    'If the edit adds them: the rule in corgi work is no comments, except one line for a why the code cannot show. ' +
    'Take the others out now, before the diff is read.'
}

export function hint(command: string, text: string): string | undefined {
  const refused = refusedHint(command, text)
  if (refused !== undefined) {
    return refused
  }
  if (/graphql/.test(command) && /Could not coerce value|provided invalid value/.test(text)) {
    return 'A GraphQL variable arrived empty. For review threads, `corgi agent watch pr threads <url> <url>...` ' +
      'reads every open thread of every PR/MR with the thread id and reply-to id, GitHub or GitLab, in one call.'
  }
  if (/\bgh\s+pr\s+checks\b/.test(command) && /no checks reported/.test(text)) {
    return 'The checks are not registered yet right after a push. Wait for them inside one background command: ' +
      '`until [ "$(gh pr checks <n> --json name -q length 2>/dev/null)" -gt 0 ] 2>/dev/null; do sleep 10; done; gh pr checks <n> --watch --fail-fast`.'
  }
  if (/\bcorgi\b.*\bchat\b/.test(command) && /token_revoked|invalid_auth|account_inactive/.test(text)) {
    return 'The stored Slack token is dead, so nothing was posted. Tell the user in one line, with the text to paste themselves, ' +
      'and the fix: `corgi agent watch auth slack --token <new token>` (`corgi agent doctor` names which token).'
  }
  if (/\(eval\):\d+: no matches found: |\bzsh:(?:\d+:)? no matches found: /.test(text)) {
    return 'zsh stopped the whole line: a glob matched no file, so nothing after it ran either. ' +
      'List with `find <dir> -name "<pattern>"`, or let the glob be empty with `<pattern>(N)`, and run the rest again.'
  }
  if (/\bcat\b/.test(command) && /cat: illegal option -- A/.test(text)) {
    return 'macOS `cat` has no -A. `cat -vet <file>` shows the same: line ends as $, tabs as ^I.'
  }
  if (/\bsed\b/.test(command) && /sed: \d+: "[^\n]*: (?:extra characters after \\ at the end of|command [aic] expects \\ followed by text|invalid command code|extra characters at the end of)/.test(text)) {
    return 'This is BSD sed (macOS): `-i` needs `-i \'\'`, a replacement cannot hold `\\n`, and a/i/c need a real line break. ' +
      'Change the file with `perl -pi -e \'s/old/new/\' <file>`, or the Edit tool.'
  }
  if (/\bpython3?\b|\.py\b/.test(command) && /No module named '?PIL'?/.test(text)) {
    return 'PIL is not installed here. Resize, crop or convert with `sips` (macOS) or `magick`; do not pip install.'
  }
  return undefined
}
