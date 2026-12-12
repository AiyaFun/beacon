import { api } from '@/lib/api';

export async function actCreateOrder(data: { plan: string; periodMonths: number }) {
  return await api.post('/api/app/billing/orders', data);
}

export async function actPollOrder(outTradeNo: string) {
  return await api.post('/api/app/billing/orders/poll', { outTradeNo });
}

export async function actMockPay(outTradeNo: string) {
  return await api.post('/api/app/billing/orders/mock-pay', { outTradeNo });
}

export async function actRefundPreview(outTradeNo: string) {
  return await api.post('/api/app/billing/refund-preview', { outTradeNo });
}

export async function actRefundOrder(outTradeNo: string) {
  return await api.post('/api/app/billing/refund', { outTradeNo });
}
