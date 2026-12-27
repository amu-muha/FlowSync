export type Role = 'ADMIN' | 'MANAGER' | 'CUSTOMER';

export interface User {
  id: string;
  email: string;
  fullName: string;
  role: Role;
  isActive: boolean;
  createdAt: string;
}

export interface TokenPair {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
  user: User;
}

export interface ApiResponse<T> {
  success: boolean;
  message: string;
  data: T;
}

export interface Product {
  id: string;
  sku: string;
  name: string;
  description: string;
  priceCents: number;
  isActive: boolean;
  availableQty: number;
  reservedQty: number;
  createdAt: string;
  updatedAt: string;
}

export type OrderStatus =
  | 'PENDING'
  | 'PROCESSING'
  | 'CONFIRMED'
  | 'FAILED'
  | 'CANCELLED'
  | 'COMPLETED';

export interface OrderSummary {
  id: string;
  userId: string;
  status: OrderStatus;
  totalAmount: number;
  failureReason?: string;
  createdAt: string;
  updatedAt: string;
}

export interface OrderItemDetail {
  id: string;
  productId: string;
  productName: string;
  productSku: string;
  quantity: number;
  unitPrice: number;
}

export interface OrderDetail extends OrderSummary {
  items: OrderItemDetail[];
}

export interface OrderEventRecord {
  id: string;
  eventId: string;
  eventType: string;
  consumerName: string;
  status: string;
  errorMessage?: string;
  attemptCount: number;
  processedAt?: string;
  createdAt: string;
}

export interface NotificationItem {
  id: string;
  eventId: string;
  title: string;
  message: string;
  type: string;
  metadata: Record<string, unknown>;
  isRead: boolean;
  readAt?: string;
  createdAt: string;
}

export interface EventRecord {
  id: string;
  eventId: string;
  eventType: string;
  aggregateId: string;
  consumerName: string;
  payload: unknown;
  status: string;
  errorMessage?: string;
  attemptCount: number;
  processedAt?: string;
  createdAt: string;
}

export interface WorkerJob {
  id: string;
  workerId: string;
  workerType: string;
  status: string;
  effectiveStatus: string;
  processedCount: number;
  failedCount: number;
  lastHeartbeatAt: string;
  startedAt: string;
}

export interface WorkerHealthResponse {
  onlineCount: number;
  staleCount: number;
  workers: WorkerJob[];
}

export interface DeadLetterEvent {
  id: string;
  originalEventId: string;
  eventType: string;
  queueName: string;
  payload: unknown;
  failureReason: string;
  attemptCount: number;
  replayedAt?: string;
  createdAt: string;
}

export interface WebhookEvent {
  id: string;
  provider: string;
  externalEventId: string;
  eventType: string;
  payload: unknown;
  signatureValid: boolean;
  status: string;
  receivedAt: string;
  processedAt?: string;
}

export interface OrderAnalytics {
  total_orders: number;
  pending_orders: number;
  processing_orders: number;
  confirmed_orders: number;
  failed_orders: number;
  cancelled_orders: number;
  completed_orders: number;
  total_revenue_cents: number;
}

export interface EventAnalytics {
  total: number;
  processed: number;
  failed: number;
  pending: number;
  processing: number;
  unpublishedOutbox: number;
}

export interface WorkerAnalytics {
  total_workers: number;
  online_workers: number;
  total_processed: number;
  total_failed: number;
}

export interface FailureAnalytics {
  failed_orders: number;
  failed_events: number;
  dead_letter_count: number;
  unreplayed_dlq_count: number;
  failed_webhooks: number;
}

export interface WSMessage {
  eventId: string;
  event: string;
  data: {
    orderId?: string;
    status?: OrderStatus;
    timestamp?: string;
  };
}

