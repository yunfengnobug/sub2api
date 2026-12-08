import { describe, expect, it } from 'vitest'
import { baseCompile } from '@intlify/message-compiler'

import en from '../locales/en'
import zh from '../locales/zh'

// vue-i18n 在运行时才编译消息：文案里未转义的花括号（如内嵌 JSON 示例
// "{\"user-agent\": ...}"）会在渲染时抛 "Invalid token in placeholder"，
// 直接炸掉整个组件树，且构建期完全无感。本测试把全部文案预编译一遍，
// 将该类问题固化为显式失败。字面量花括号请用 {'{'} / {'}'} 转义，
// 整段 JSON 示例可写成 {'{"k":1}'}，或将语言中立的示例文本移出 i18n。

const PENDING_PRICE_EXAMPLE_JSON =
  '{"gpt-4.1":{"input_per_million":2,"output_per_million":8},"dall-e-3":{"billing_mode":"per_request","per_request_price":0.04}}'

function renderedStaticMessage(source: string): string {
  const errors: string[] = []
  const { ast } = baseCompile(source, {
    onError: (err) => {
      errors.push(err.message)
    }
  })
  expect(errors).toEqual([])
  // NodeTypes is a const enum (Resource 0, Message 2, Text 3, Literal 9) and is
  // erased from the runtime build, so compare the numeric tags directly.
  const body = ast.body as { type: number; items?: Array<{ type: number; value?: string }> }
  if (body.type !== 2 || !body.items) {
    throw new Error('expected a single message')
  }
  return body.items
    .map((item) => {
      if (item.type === 3 || item.type === 9) {
        return item.value ?? ''
      }
      throw new Error(`unexpected message node ${item.type}`)
    })
    .join('')
}

function collectCompileErrors(node: unknown, path: string, out: string[]): void {
  if (typeof node === 'string') {
    baseCompile(node, {
      onError: (err) => {
        out.push(`${path}: ${err.message}`)
      }
    })
    return
  }
  if (Array.isArray(node)) {
    node.forEach((item, index) => collectCompileErrors(item, `${path}[${index}]`, out))
    return
  }
  if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node as Record<string, unknown>)) {
      collectCompileErrors(value, path ? `${path}.${key}` : key, out)
    }
  }
}

describe('locale messages compile', () => {
  it.each([
    ['zh', zh],
    ['en', en]
  ] as const)('%s messages all compile without placeholder errors', (locale, messages) => {
    const errors: string[] = []
    collectCompileErrors(messages, locale, errors)
    expect(errors).toEqual([])
  })

  it.each([
    [
      'en',
      en.admin.upstreamSync.pendingPrices.example,
      `Example: ${PENDING_PRICE_EXAMPLE_JSON}. input_per_million is converted to the per-token list price stored on the channel.`
    ],
    [
      'zh',
      zh.admin.upstreamSync.pendingPrices.example,
      `示例：${PENDING_PRICE_EXAMPLE_JSON}。input_per_million 会换算成渠道使用的每 token 标价。`
    ]
  ] as const)('%s pending price example stays pasteable JSON', (_locale, message, expected) => {
    expect(renderedStaticMessage(message)).toBe(expected)
  })
})
