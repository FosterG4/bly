-- Goal 2 monitoring: server specs, raw 10 s samples and 1 m / 15 m rollups.
-- Time-partitioned in the existing PostgreSQL (no new database).
CREATE TABLE IF NOT EXISTS server_specs (
    server_id    uuid PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    specs        jsonb NOT NULL DEFAULT '{}'::jsonb,
    collected_at timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS metric_samples (
    server_id     uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    at            timestamptz NOT NULL,
    cpu_pct       double precision,
    mem_avail_pct double precision,
    disk_max_pct  double precision,
    io_busy_pct   double precision,
    net_rx_bps    double precision,
    net_tx_bps    double precision,
    data          jsonb NOT NULL,
    PRIMARY KEY (server_id, at)
) PARTITION BY RANGE (at);

CREATE TABLE IF NOT EXISTS metric_samples_default PARTITION OF metric_samples DEFAULT;
CREATE INDEX IF NOT EXISTS metric_samples_at_idx ON metric_samples (at);

CREATE TABLE IF NOT EXISTS metric_rollups (
    server_id     uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    bucket        timestamptz NOT NULL,
    step_sec      integer NOT NULL,
    cpu_avg       double precision,
    cpu_max       double precision,
    mem_avail_avg double precision,
    mem_avail_min double precision,
    disk_avg      double precision,
    disk_max      double precision,
    io_avg        double precision,
    io_max        double precision,
    net_rx_avg    double precision,
    net_rx_max    double precision,
    net_tx_avg    double precision,
    net_tx_max    double precision,
    samples       integer NOT NULL DEFAULT 0,
    PRIMARY KEY (server_id, bucket, step_sec)
) PARTITION BY RANGE (bucket);

CREATE TABLE IF NOT EXISTS metric_rollups_default PARTITION OF metric_rollups DEFAULT;
CREATE INDEX IF NOT EXISTS metric_rollups_bucket_idx ON metric_rollups (bucket);
