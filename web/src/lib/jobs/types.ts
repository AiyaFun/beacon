export type JobTrack = 'broadcast' | 'batch_tenant' | 'event';

export type JobName =
  | 'ingest_hot'
  | 'cluster_topics'
  | 'crawl_competitors'
  | 'daily_recommend'
  | 'push_daily_brief'
  | 'replenish_evergreen'
  | 'backfill_metrics'
  | 'optimize_memory'
  | 'generate_reviews'
  | 'weekly_review'
  | 'plan_expiry_notice'
  | 'reconcile_orders'
  | 'purge_retention'
  | 'run_scheduled_agents'
  | 'run_agent_loop'
  | 'tick_agent_runs'
  | 'sweep_local_recipes';

export type JobPayload = Record<string, unknown>;
export type JobHandler = (payload: JobPayload) => Promise<{ detail?: string }>;

export interface JobQueue {
  readonly kind: 'inprocess' | 'bullmq';
  enqueue(name: JobName, payload?: JobPayload): Promise<void>;
  register(name: JobName, handler: JobHandler): void;
  schedule(name: JobName, cron: string, payload?: JobPayload): Promise<void>;
  resetSchedules(): Promise<number>;
  close(): Promise<void>;
}

export const JOB_TRACK: Record<JobName, JobTrack> = {
  ingest_hot: 'broadcast',
  cluster_topics: 'broadcast',
  crawl_competitors: 'broadcast',
  daily_recommend: 'batch_tenant',
  push_daily_brief: 'batch_tenant',
  replenish_evergreen: 'batch_tenant',
  backfill_metrics: 'event',
  optimize_memory: 'batch_tenant',
  generate_reviews: 'batch_tenant',
  weekly_review: 'batch_tenant',
  plan_expiry_notice: 'batch_tenant',
  reconcile_orders: 'broadcast',
  purge_retention: 'broadcast',
  run_scheduled_agents: 'broadcast',
  run_agent_loop: 'event',
  tick_agent_runs: 'broadcast',
  sweep_local_recipes: 'broadcast',
};
