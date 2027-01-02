import { describe, it, expect, vi, afterEach } from 'vitest';
import { apiRequest, ApiError } from '../api';

describe('Batch 01 apiRequest error envelope handling', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('parses standard {error: {code, message}} envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: { code: 'BOT_TEST_FAILED', message: 'bot is degraded' } }), {
          status: 502,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    );
    await expect(apiRequest('/api/v1/bots/bot-1/test', { method: 'POST' })).rejects.toMatchObject({
      name: 'ApiError',
      status: 502,
      code: 'BOT_TEST_FAILED',
      message: 'bot is degraded',
    } satisfies Partial<ApiError>);
  });

  it('parses flat string {error: "..."} fallback', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ bot: { id: 'bot-1' }, error: 'Telegram 429 retry after 15' }), {
          status: 502,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    );
    await expect(apiRequest('/api/v1/bots/bot-1/test', { method: 'POST' })).rejects.toMatchObject({
      name: 'ApiError',
      status: 502,
      code: 'HTTP_ERROR',
      message: 'Telegram 429 retry after 15',
    } satisfies Partial<ApiError>);
  });
});
