import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import { api } from './api'

/** Resolves /e/:channel/:code to the episode detail query. */
export function useEpisodeFromRoute() {
  const { channel = '', code = '' } = useParams()
  const lookup = useQuery({
    queryKey: ['lookup', channel, code],
    queryFn: () => api.lookup(channel, code),
    staleTime: Infinity,
  })
  const id = lookup.data?.id
  const detail = useQuery({
    queryKey: ['episode', id],
    queryFn: () => api.episode(id!),
    enabled: id !== undefined,
  })
  return { id, detail, error: lookup.error ?? detail.error, loading: lookup.isLoading || detail.isLoading }
}
