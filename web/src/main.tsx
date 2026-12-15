import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider, createRouter, defaultParseSearch } from '@tanstack/react-router'
import './index.css'
import './i18n'
import { routeTree } from './routeTree.gen'
import { ThemeProvider } from '@/components/theme-provider'
import { TooltipProvider } from '@/components/ui/tooltip'
import { Toaster } from '@/components/ui/sonner'

const router = createRouter({
  routeTree,
  basepath: '/',
  parseSearch: (raw) => {
    const params = defaultParseSearch(raw)
    // A pasted ?q=2302.02450 is an arXiv identifier. JSON number parsing
    // would drop the last zero before the route can validate the input.
    if ('q' in params && typeof params.q === 'number') {
      return { ...params, q: new URLSearchParams(raw).get('q') }
    }
    return params
  },
  defaultPreload: 'intent',
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TooltipProvider delayDuration={200}>
          <RouterProvider router={router} />
          <Toaster richColors closeButton position="top-right" />
        </TooltipProvider>
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>,
)
