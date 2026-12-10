import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { Action, Here, Limit, PaneIdea, Snapshot, Waiting } from '../types'
import {
  actionsIn, blame, budgetOf, cardsOf, failureOf, fiveHourOf, fiveHourWhen, glyph, hereLine, hereOf, ideaPrompt, ideasOf, limitOf, readBoard, reviewsOf, sessionsOf, settle, signature, stackOf, statusText, waitingOf,
} from './board'

const waiting = atom({ plugin: 'corgi-band', key: 'waiting' } as const, [] as Waiting[])
const here = atom({ plugin: 'corgi-band', key: 'here' } as const, null as Here | null)
const actions = atom({ plugin: 'corgi-band', key: 'actions' } as const, [] as Action[])
const limit = atom({ plugin: 'corgi-band', key: 'limit' } as const, null as Limit | null)
const ideas = atom({ plugin: 'corgi-band', key: 'ideas' } as const, [] as PaneIdea[])
const hidden = atom({ plugin: 'corgi-band', key: 'hidden' } as const, '')
const snapshot = atom({ plugin: 'corgi-band', key: 'snapshot' } as const, null as Snapshot | null)

const PANE = 'corgi-board'

const POLL_MS = 20_000

const me = { id: '', configDir: '', wantsPane: false }

async function runJSON($: EngineInterface, argv: string[]): Promise<string | undefined> {
  try {
    const out = await $.process.run(argv, { timeoutMs: 15_000 })
    return out.exitCode === 0 ? out.stdout : undefined
  } catch {
    return undefined
  }
}

async function openLink($: EngineInterface, link: string): Promise<void> {
  const opened = await $.process.run(['open', link]).catch(() => undefined)
  if (opened?.exitCode !== 0) await $.process.run(['xdg-open', link]).catch(() => undefined)
}

async function refreshPane($: EngineInterface): Promise<void> {
  const [boardOut, kanbanOut, stackOut, ideasOut, reviewsOut] = await Promise.all([
    runJSON($, ['corgi', '--json', 'agent', 'sessions']),
    runJSON($, ['corgi', '--json', 'agent', 'kanban']),
    runJSON($, ['corgi', '--json', 'status']),
    runJSON($, ['corgi', '--json', 'idea', 'list']),
    runJSON($, ['corgi', '--json', 'agent', 'reviews']),
  ])
  const board = boardOut === undefined ? undefined : readBoard(boardOut)
  const now = await $.clock.now()
  const next: Snapshot = {
    sessions: board ? sessionsOf(board) : [],
    cards: kanbanOut ? cardsOf(kanbanOut).slice(0, 8) : [],
    stack: stackOut ? stackOf(stackOut) : [],
    ideas: ideasOut ? ideasOf(ideasOut).slice(0, 6) : [],
    reviews: reviewsOut ? reviewsOf(reviewsOut).slice(0, 6) : [],
    budget: board ? budgetOf(board, me.configDir, now) : undefined,
    at: now,
  }
  await update($, snapshot, () => next)
}

async function refresh($: EngineInterface): Promise<boolean> {
  let out
  try {
    out = await $.process.run(['corgi', '--json', 'agent', 'sessions'], { timeoutMs: 10_000 })
  } catch {
    return false
  }
  const board = out.exitCode === 0 ? readBoard(out.stdout) : undefined
  if (board === undefined) return true
  const now = await $.clock.now()
  const list = waitingOf(board, me.id)
  await update($, waiting, () => list)
  const mine = hereOf(board, me.id) ?? null
  await update($, here, () => mine)
  const near = limitOf(board, me.configDir, now) ?? null
  await update($, limit, () => near)
  const pages = await runJSON($, ['corgi', '--json', 'idea', 'list'])
  await update($, ideas, () => (pages ? ideasOf(pages).filter(i => i.forAgent > 0) : []))
  $.ui.status(statusText(list.length, fiveHourOf(board, me.configDir, now), fiveHourWhen(board, me.configDir, now)))
  if (me.wantsPane) await refreshPane($)
  return true
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    me.id = await $.session.id()
    me.configDir = (await $.env.get('CLAUDE_CONFIG_DIR')) ?? ''
    if (!e.isInteractive) return next(e)
    await $.command.register({ name: 'corgi', description: 'corgi board: sessions waiting on you, tickets, the stack, the budget' })
    void refresh($).then(found => {
      if (found) $.clock.every(POLL_MS, () => void refresh($))
    })
    return next(e)
  })

  on('command.run', { command: 'corgi' }, async $ => {
    me.wantsPane = true
    await $.ui.open({ id: PANE, title: 'corgi' })
    await refreshPane($)
    return { text: 'corgi board opened.' }
  })

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const { Box, Button, Text } = $.ui.resolve(e)
    const snap = await read($, snapshot)
    if (snap === null) return <Text dimColor>Reading corgi…</Text>
    const down = snap.stack.filter(s => !s.isHealthy)

    return (
      <Box flexDirection="column">
        <Box>
          <Text bold>Sessions </Text>
          <Button key="refresh" label="Refresh" plain dimColor onPress={() => refreshPane($)} />
        </Box>
        {snap.sessions.length === 0 && <Text dimColor>  none running</Text>}
        {snap.sessions.map(s => (
          <Box key={`s-${s.id}`}>
            <Text color={s.status === 'needs_input' ? 'yellow' : s.status === 'working' ? 'green' : undefined}>{glyph(s.status)} </Text>
            <Text wrap="truncate-end" dimColor={s.id === me.id}>
              {s.name}
              {s.what ? ` · ${s.what}` : ''}
              {s.context !== undefined ? ` · ${s.context}%` : ''}
              {s.id === me.id ? ' (here)' : ''}{' '}
            </Text>
            {s.id !== me.id && (
              <Button key={`focus-${s.id}`} label="Focus" onPress={() => void runJSON($, ['corgi', 'agent', 'focus', s.id])} />
            )}
          </Box>
        ))}
        <Text> </Text>
        <Text bold>Tickets</Text>
        {snap.cards.length === 0 && <Text dimColor>  nothing waiting</Text>}
        {snap.cards.map(c => (
          <Box key={`c-${c.ref}`}>
            <Text dimColor>{c.column.padEnd(8)}</Text>
            <Text wrap="truncate-end">
              {c.ref} {c.title}{' '}
            </Text>
            {c.column !== 'Running' && (
              <Button key={`work-${c.ref}`} label="Work on it" onPress={() => void runJSON($, ['corgi', 'agent', 'watch', 'work', c.ref])} />
            )}
          </Box>
        ))}
        {snap.ideas.length > 0 && (
          <Box flexDirection="column">
            <Text> </Text>
            <Text bold>Ideas</Text>
            {snap.ideas.map(i => (
              <Box key={`i-${i.slug}`}>
                <Text wrap="truncate-end">
                  {i.name}
                  {i.open > 0 ? ` · ${i.open} open` : ''}
                  {i.forAgent > 0 ? ` · ${i.forAgent} for the agent` : ''}{' '}
                </Text>
                {i.link !== '' && <Button key={`open-${i.slug}`} label="Open" onPress={() => void openLink($, i.link)} />}
                {i.forAgent > 0 && <Text> </Text>}
                {i.forAgent > 0 && (
                  <Button key={`answer-${i.slug}`} label="Answer" onPress={() => void $.prompt.submit({ text: ideaPrompt(i.slug) })} />
                )}
              </Box>
            ))}
          </Box>
        )}
        {snap.reviews.length > 0 && (
          <Box flexDirection="column">
            <Text> </Text>
            <Text bold>Pull requests</Text>
            {snap.reviews.map(r => (
              <Box key={`r-${r.ref}`}>
                <Text color={r.group === 'ready' ? 'green' : 'yellow'}>{r.group === 'ready' ? 'merge   ' : 'review  '}</Text>
                <Text wrap="truncate-end">
                  {r.ref} {r.title}{' '}
                </Text>
                <Button key={`pr-${r.ref}`} label="Open" onPress={() => void openLink($, r.link)} />
              </Box>
            ))}
          </Box>
        )}
        {snap.stack.length > 0 && (
          <Box flexDirection="column">
            <Text> </Text>
            <Text bold>Stack</Text>
            <Text wrap="wrap">
              {snap.stack.map(s => `${s.isHealthy ? '✓' : '✗'} ${s.label}${s.port ? ` :${s.port}` : ''}`).join('   ')}
            </Text>
            {down.length > 0 && <Text color="red">{down.length} down - ask me to debug it, or run corgi run</Text>}
          </Box>
        )}
        {snap.budget !== undefined && (
          <Box flexDirection="column">
            <Text> </Text>
            <Text dimColor>budget {snap.budget}</Text>
          </Box>
        )}
      </Box>
    )
  })

  on('prompt.submit', async ($, e, next) => {
    await update($, actions, () => [])
    return next(e)
  }).catch(($, e, next) => next(e))

  on('tool.call', { tool: 'Bash' }, async ($, e, next) => {
    const labels = actionsIn(e.command)
    if (labels.length === 0) return next(e)
    const ran = await next(e)
    const text = ran.deny ?? ran.text ?? ''
    const why = failureOf(ran.isError === true, text)
    if (why === undefined) {
      await update($, actions, list => list.filter(a => !labels.includes(a.label)))
    } else {
      await update($, actions, list => [...list, ...settle(blame(labels, text), why)].slice(-6))
    }
    return ran
  }).catch(($, e, next) => next(e))

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    const list = await read($, waiting)
    const failed = e.props.isWorking ? [] : await read($, actions)
    const mine = e.props.isWorking ? null : await read($, here)
    const near = e.props.isWorking ? null : await read($, limit)
    const pages = e.props.isWorking ? [] : await read($, ideas)
    const shownNow = signature(list, failed, mine ?? undefined, near ?? undefined, pages)
    const isHidden = (await read($, hidden)) === shownNow
    if (e.props.hasSurvey || isHidden || (list.length === 0 && failed.length === 0 && mine === null && near === null && pages.length === 0)) {
      return next(e)
    }
    const { Box, Button, Text } = $.ui.resolve(e)
    const shown = list.slice(0, 3)
    const answer = async (id: string, word: string) => {
      const out = await $.process.run(['corgi', 'agent', 'answer', id, word]).catch(() => undefined)
      if (out?.exitCode !== 0) await $.process.run(['corgi', 'agent', 'focus', id]).catch(() => undefined)
      await refresh($)
    }

    return (
      <Box flexDirection="column">
        {shown.map(w => (
          <Box key={`w-${w.id}`}>
            <Text color="yellow">◐ </Text>
            <Text wrap="truncate-end">
              {w.name} waits on you: {w.what}{' '}
            </Text>
            {w.canAnswer && <Button key={`allow-${w.id}`} label="Allow" onPress={() => void answer(w.id, 'allow')} />}
            {w.canAnswer && <Text> </Text>}
            {w.canAnswer && <Button key={`deny-${w.id}`} label="Deny" onPress={() => void answer(w.id, 'deny')} />}
            {w.canAnswer && <Text> </Text>}
            <Button
              key={`focus-${w.id}`}
              label="Focus"
              onPress={() => void $.process.run(['corgi', 'agent', 'focus', w.id]).catch(() => undefined)}
            />
          </Box>
        ))}
        {list.length > shown.length && <Text dimColor>+{list.length - shown.length} more waiting</Text>}
        {mine !== null && (
          <Box>
            <Text color={mine.fix ? 'red' : undefined} dimColor={!mine.fix}>{mine.fix ? '✗ ' : '· '}</Text>
            <Text wrap="truncate-end">this branch: {hereLine(mine)} </Text>
            {mine.fix && (
              <Button key="fix" label="Fix it" onPress={() => void $.prompt.submit({ text: mine.fix! })} />
            )}
          </Box>
        )}
        {pages.slice(0, 2).map(i => (
          <Box key={`idea-${i.slug}`}>
            <Text color="yellow">◐ </Text>
            <Text wrap="truncate-end">
              idea {i.name}: {i.forAgent} {i.forAgent === 1 ? 'comment waits' : 'comments wait'} for an answer{' '}
            </Text>
            <Button key={`idea-answer-${i.slug}`} label="Answer" onPress={() => void $.prompt.submit({ text: ideaPrompt(i.slug) })} />
            {i.link !== '' && <Text> </Text>}
            {i.link !== '' && <Button key={`idea-open-${i.slug}`} label="Open" onPress={() => void openLink($, i.link)} />}
          </Box>
        ))}
        {near !== null && (
          <Box>
            <Text color="yellow">◐ </Text>
            <Text wrap="truncate-end">5-hour limit at {near.percent}%{near.when ? ` · ${near.when}` : ''} </Text>
            {near.carryTo !== undefined && (
              <Button
                key="carry"
                label={`Carry to ${near.carryTo}`}
                onPress={() => void $.process.run(['corgi', 'agent', 'carry', me.id, '--profile', near.carryTo!]).catch(() => undefined)}
              />
            )}
          </Box>
        )}
        {failed.map((a, i) => (
          <Box key={`f-${i}`}>
            <Text color="red">✗ </Text>
            <Text wrap="truncate-end">
              {a.label} failed: {a.why}{' '}
            </Text>
          </Box>
        ))}
        <Box>
          <Button
            key="hide"
            label="Hide"
            plain
            dimColor
            onPress={() => update($, hidden, () => shownNow)}
          />
        </Box>
      </Box>
    )
  })
}
