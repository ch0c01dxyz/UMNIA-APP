export function focusChangeStatus(status?: HTMLElement) {
  // WebKit can ignore focus just after a modal closes. Reveal the message first.
  status?.scrollIntoView({ block: 'center' })
  status?.focus()
}
