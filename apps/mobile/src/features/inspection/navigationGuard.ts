let dirty = false
let working = false
export function setEntryDirty(value: boolean) {
  dirty = value
}
export function entryIsDirty() {
  return dirty
}
export function setWorking(value: boolean) {
  working = value
}
export function operationIsWorking() {
  return working
}
