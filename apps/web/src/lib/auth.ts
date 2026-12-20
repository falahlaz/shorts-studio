import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, type User } from './api'

export function useMe() {
  return useQuery<User | null>({
    queryKey: ['me'],
    queryFn: async () => {
      try {
        return await api.me()
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null
        throw e
      }
    },
    staleTime: 60_000,
  })
}

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ username, password }: { username: string; password: string }) => api.login(username, password),
    onSuccess: (user) => qc.setQueryData(['me'], user),
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: api.logout,
    onSuccess: () => {
      qc.clear()
      qc.setQueryData(['me'], null)
    },
  })
}

/** Where a user lands after login. */
export function homeFor(user: User) {
  return user.role === 'publisher' ? '/upload' : '/'
}
