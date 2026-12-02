import type { Plan, Reach } from './api/client'

type Translate = (key: string, params?: Record<string, unknown>) => string

type Channel = 'sms' | 'email'

/** Whether each customer gets one message, on the first of the plan's channels that reaches them (DECISIONS.md, 41). */
export const firstAvailable = (p: Plan) => p.channel_mode === 'first_available' && p.channels.length === 2

/** The plan's channels in words: "SMS, Email", or with a fallback "SMS, otherwise Email". */
export function channelsText(p: Plan, t: Translate): string {
  const names = p.channels.map((c) => t(`channel.${c}`))
  return firstAvailable(p) ? t('campaign.channels_fallback', { first: names[0], second: names[1] }) : names.join(', ')
}

/** How a fallback plan's audience splits: reached on the first channel, on the second instead, or not at all. */
export function fallbackReach(p: Plan, r: Reach) {
  if (!firstAvailable(p)) return null
  const [first, second] = p.channels as [Channel, Channel]
  const onFirst = r[first]
  const onSecond = Math.max(r[second] - r.both, 0)
  return { first, second, onFirst, onSecond, none: Math.max(r.total - onFirst - onSecond, 0) }
}

/** About how many messages a send makes: one per reachable customer and channel, or one per customer with a fallback. */
export function expectedMessages(p: Plan, r: Reach): number {
  const f = fallbackReach(p, r)
  if (f) return f.onFirst + f.onSecond
  return p.channels.reduce((sum, c) => sum + r[c as Channel], 0)
}
