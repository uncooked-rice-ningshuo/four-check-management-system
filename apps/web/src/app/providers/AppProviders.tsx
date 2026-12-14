import { App as AntDesignApp, ConfigProvider } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter } from 'react-router-dom'
import type { ReactNode } from 'react'
import { brandPrimary, brandWarning, brandFontFamily } from '@four-check/design-tokens'
import { AuthProvider } from './AuthProvider'

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } })

export function AppProviders({ children }: { children: ReactNode }) {
  return <ConfigProvider theme={{ token: { colorPrimary: brandPrimary, colorWarning: brandWarning, borderRadius: 8, fontFamily: brandFontFamily } }}><AntDesignApp><QueryClientProvider client={queryClient}><BrowserRouter><AuthProvider>{children}</AuthProvider></BrowserRouter></QueryClientProvider></AntDesignApp></ConfigProvider>
}
