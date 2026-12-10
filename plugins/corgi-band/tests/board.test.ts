import { describe, expect, test } from 'claude-code/testing'

import { actionsIn, blame, failureOf, fiveHourOf, fiveHourWhen, hereOf, ideaPrompt, ideasOf, reviewsOf, statusText, waitingOf } from '../hooks/board'

describe('board helpers', () => {
  test('names the outward actions in a command', () => {
    expect(actionsIn('corgi agent chat announce "[ABC-1] Phone" https://github.com/a/b/pull/5 2>&1 | head -2')).toEqual(['Slack post'])
    expect(actionsIn('corgi agent watch move ABC-1 "Code review" && git -C api push -u origin feature/x')).toEqual(['moved ABC-1 → Code review', 'git push'])
    expect(actionsIn('corgi --json agent watch pr ready https://github.com/acme/api/pull/42')).toEqual(['PR ready api#42'])
    expect(actionsIn('git push --dry-run origin x')).toEqual([])
    expect(actionsIn('corgi agent watch board --refresh')).toEqual([])
  })

  test('reads a failure even when a pipe hid the exit code', () => {
    expect(failureOf(false, 'Error: slack conversations.list: token_revoked\nUsage:')).toBe('Error: slack conversations.list: token_revoked')
    expect(failureOf(true, 'Exit code 1\n ! [rejected] main -> main (fetch first)')).toContain('[rejected]')
    expect(failureOf(false, 'posted as bot: https://x.slack.com/p1')).toBe(undefined)
    expect(failureOf(true, '[Request interrupted by user for tool use]')).toBe(undefined)
  })

  test('blames the action the output names, or all of them when it names none', () => {
    expect(blame(['gh pr create', 'git push'], ' ! [rejected] main -> main (fetch first)')).toEqual(['git push'])
    expect(blame(['gh pr create', 'git push'], 'pull request create failed: GraphQL: no commits')).toEqual(['gh pr create'])
    expect(blame(['gh pr create', 'git push'], 'error: something else')).toEqual(['gh pr create', 'git push'])
  })

  test('lists other sessions that wait, not this one', () => {
    const board = {
      sessions: [
        { id: 'me', status: 'needs_input', title: 'this one' },
        { id: 'a1', status: 'needs_input', title: 'ABC-8 stories', pending: { tool: 'Bash', subject: 'rm -rf build' } },
        { id: 'b2', status: 'working', title: 'busy' },
      ],
    }
    expect(waitingOf(board, 'me')).toEqual([{ id: 'a1', name: 'ABC-8 stories', what: 'Bash rm -rf build', canAnswer: true }])
  })

  test('says the budget only while its window is the current one and high', () => {
    const now = Date.parse('2026-10-06T12:00:00Z')
    const board = { accounts: [{ configDir: '', limits: { fiveHour: { percent: 91, resetsAt: '2026-10-06T15:00:00Z' } } }] }
    expect(fiveHourOf(board, '', now)).toBe(91)
    expect(fiveHourOf(board, '', Date.parse('2026-10-07T00:00:00Z'))).toBe(undefined)
    expect(statusText(2, 91)).toBe('corgi · 2 waiting on you · 5h 91%')
    expect(statusText(0, 40)).toBe(undefined)
  })

  test('says when the window resets, and how old the reading is once it is old', () => {
    const now = Date.parse('2026-10-06T12:00:00Z')
    const fresh = { accounts: [{ configDir: '', limits: { fetchedAt: '2026-10-06T11:55:00Z', fiveHour: { percent: 91, resetsAt: '2026-10-06T13:30:00Z' } } }] }
    expect(fiveHourWhen(fresh, '', now)).toBe('resets in 1h 30m')
    const old = { accounts: [{ configDir: '', limits: { fetchedAt: '2026-10-06T11:20:00Z', fiveHour: { percent: 91, resetsAt: '2026-10-06T12:45:00Z' } } }] }
    expect(fiveHourWhen(old, '', now)).toBe('resets in 45m · read 40m ago')
    expect(statusText(0, 91, 'resets in 45m')).toBe('corgi · 5h 91% · resets in 45m')
    expect(fiveHourWhen({}, '', now)).toBe('')
  })

  test('lists idea pages with the ones that wait for the agent first', () => {
    const out = JSON.stringify({ ideas: [
      { slug: 'checkout', name: 'Checkout', open: 3, forAgent: 0, link: 'http://localhost/idea/checkout' },
      { slug: 'rota', title: 'Rota', open: 1, forAgent: 1, share: 'https://example.test/idea/rota?k=1', link: 'http://localhost/idea/rota' },
      { name: 'no slug' },
    ] })
    expect(ideasOf(out).map(i => [i.slug, i.name, i.forAgent, i.link])).toEqual([
      ['rota', 'Rota', 1, 'https://example.test/idea/rota?k=1'],
      ['checkout', 'Checkout', 0, 'http://localhost/idea/checkout'],
    ])
    expect(ideasOf('not json')).toEqual([])
    expect(ideaPrompt('rota')).toContain('corgi idea show rota')
  })

  test('lists only the pull requests that wait for a person, yours to merge first', () => {
    const out = JSON.stringify({ reviews: [
      { ref: 'web#9', group: 'open', mine: true, link: 'l1' },
      { ref: 'api#7', group: 'toReview', mine: false, link: 'l2', title: 'Rate limit' },
      { ref: 'api#418', group: 'ready', mine: true, link: 'l3' },
      { ref: 'api#1', group: 'ready', mine: false, link: 'l4' },
    ] })
    expect(reviewsOf(out).map(r => r.ref)).toEqual(['api#418', 'api#7'])
  })
  test('says this branch only when it needs something or the context runs full', () => {
    const at = (standing: object, percent?: number) => hereOf({ sessions: [{ id: 'me', standing, context: { percent } }] }, 'me')
    expect(at({ word: 'working' }, 40)).toBe(undefined)
    expect(at({ word: 'in review' }, 40)).toBe(undefined)
    expect(at({ word: 'working' }, 75)?.context).toBe(75)
    expect(at({ word: 'checks failing', why: 'checks ✗' })?.fix).toContain('failing job')
    expect(at({ word: 'ready to merge', why: 'checks ✓ · approved' })?.fix).toBe(undefined)
    expect(hereOf({ sessions: [{ id: 'other', standing: { word: 'conflicts' } }] }, 'me')).toBe(undefined)
  })
})
