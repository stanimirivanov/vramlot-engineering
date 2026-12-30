export function resources(payload) {
  if (!Array.isArray(payload?.resources)) throw new TypeError('Expected resources array')
  for (const item of payload.resources) {
    if (typeof item?.id !== 'string' || !item.id.trim() || typeof item.available !== 'boolean') {
      throw new TypeError('Expected a resource id and boolean availability')
    }
  }
  return [...payload.resources].sort((a, b) => a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
}
