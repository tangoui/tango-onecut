export function tokenizeChinese(value: string): string[] {
  // VitePress serializes this function for the browser, so it must be self-contained.
  const words = new Intl.Segmenter('zh-CN', { granularity: 'word' })
  const tokens: string[] = []
  for (const { segment, isWordLike } of words.segment(value)) {
    if (isWordLike) tokens.push(segment)
  }
  return tokens
}
