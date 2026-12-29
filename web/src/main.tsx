import '@fontsource-variable/inter'
import '@fontsource-variable/jetbrains-mono'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import App from '@/App'
import { startInstall } from '@/lib/install'
import { startKeyboard } from '@/lib/keyboard'
import { startTheme } from '@/lib/theme'
import './index.css'

startTheme()
startInstall()
startKeyboard()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
