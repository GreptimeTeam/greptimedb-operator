CREATE TABLE s3_table (
  a INT PRIMARY KEY,
  b STRING,
  ts TIMESTAMP TIME INDEX,
)
PARTITION ON COLUMNS (a) (
  a < 1000,
  a >= 1000
);

INSERT INTO s3_table VALUES
  (100, 'a', 1),
  (200, 'b', 2),
  (1100, 'c', 3),
  (1200, 'd', 4);

SELECT flush_table('public.s3_table');
