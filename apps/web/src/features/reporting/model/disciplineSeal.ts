import { createContext } from 'react'

/** The authorized page supplies the image without embedding it in public assets or template JSON. */
export const DisciplineSealImage = createContext<string | undefined>(undefined)
