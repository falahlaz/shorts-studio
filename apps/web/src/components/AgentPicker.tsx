import { useState } from 'react'
import { Segmented } from '@/components/ui'
import type { Agent, EpisodeDetail } from '@/lib/api'
import { agentLabel } from '@/lib/format'

/** Agent for the next run: starts at the episode's last one, so its session can resume. */
export function useAgent(e: EpisodeDetail) {
  const [picked, setPicked] = useState<Agent | null>(null)
  return [picked ?? e.jobs?.[0]?.agent ?? 'codex', setPicked] as const
}

export function AgentPicker({ value, onChange, className }: { value: Agent; onChange: (a: Agent) => void; className?: string }) {
  return (
    <Segmented
      className={className}
      value={value}
      onChange={onChange}
      options={[
        { value: 'codex', label: agentLabel.codex },
        { value: 'claude', label: agentLabel.claude },
      ]}
    />
  )
}
