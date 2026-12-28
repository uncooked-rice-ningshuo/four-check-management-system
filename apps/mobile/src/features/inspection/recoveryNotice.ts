import { createContext } from 'react'
import type { Receipt } from '../operations/operation'

// A permissions change may remove the originating form as soon as a receipt arrives.
export const RecoveryNotice = createContext<(outcome: Receipt['outcome']) => void>(() => {})
