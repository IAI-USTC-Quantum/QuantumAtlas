# 论文版本与默认资产

这些 SQL 供 PostgreSQL 论文库的维护者使用，适用于 registry schema 11。它们是独立的在线扩展，不改变 Goose 版本。新装实例、克隆环境或恢复后的实例可按需安装。已有程序继续使用原表和默认指针。版本选择视图只提供查询，接入应用前请核对下面的语义。

## 默认资产

先做可恢复备份，并在隔离数据库演练。以论文表属主从本目录运行 `psql -X -v ON_ERROR_STOP=1`。安装过程中使用短锁超时，冲突时整个事务退出。原触发器负责插入、删除和版本号变化。新增触发器在资产移到另一篇论文时，按稳定顺序锁定两篇论文并重算两端指针。

```sql
BEGIN;
SET LOCAL lock_timeout = '2s';
\i default-assets.sql
COMMIT;
SELECT * FROM public.qatlas_default_asset_drift ORDER BY paper_id;
```

历史修复单独执行。先导出并检查差异清单，特别是已经合并、仍有租约或近期更新的记录。核对已审核的 CSV 只含 `paper_id,before_id,expected_id` 三列，首行是标题，空字段代表 NULL。以下操作在差异集合发生变化时整笔回滚。保管好原清单，勿提交真实标识和运维数据。

```sql
BEGIN;
SET LOCAL lock_timeout = '2s';
CREATE TEMP TABLE reviewed_defaults (
    paper_id text PRIMARY KEY, before_id bigint, expected_id bigint
) ON COMMIT DROP;
\copy reviewed_defaults FROM 'reviewed.csv' WITH (FORMAT csv, HEADER true)
\i repair-default-assets.sql
COMMIT;
```

## 版本查询

```sql
BEGIN;
SET LOCAL lock_timeout = '2s';
\i editions.sql
COMMIT;
\set paper 'qa_example'
SELECT * FROM qatlas_editions.paper_version_choices WHERE paper_id = :'paper';
SELECT * FROM qatlas_editions.paper_editions WHERE paper_id = :'paper';
SELECT * FROM qatlas_editions.edition_links WHERE paper_id = :'paper';
SELECT * FROM qatlas_editions.edition_sources WHERE paper_id = :'paper';
SELECT * FROM qatlas_editions.shared_pdf WHERE paper_id = :'paper';
```

- 版本以 `(paper_id, edition_key)` 定位，预印本编号保留完整 arXiv ID 和 vN。沿 `preprint_history` 可追溯上一个已知版本，缺号时不补造记录。补录资料后，派生的版本分类可能变化。评论继续引用固定的来源和解析编号。
- 只有作品下唯一匹配出版资产路径或明确冻结来源的非 arXiv DOI 才直接归为 `published`。它表示库内资产分类，不能证明出版社正式版字节身份。仅有 DOI 的记录保留为候选。有冲突时保留原资产或来源，避免猜测。不会因为相似标题、摘要或作者自动合并作品。
- `shared_pdf` 标出同篇出版资产与预印本具有相同已登记 SHA-256 的情况。两种标识仍保留，缺少哈希时不能据此断言文件不同。
- `paper_version_choices` 同时返回推荐引用版本、最新有效预印本、已登记完整解析包及固定 source/revision 和历史 Markdown 候选。被撤回、撤稿、取代或有争议的版本仍可追溯，默认选择排除它们。无解析时可读目标为空，读取时仍要核对实际对象和哈希。
- `review` 记录版本级人工裁决与证据。用 `curated`、`curated_sources` 登记录用稿或修订版和来源映射。多个版本可复用同一作品下的来源。单独发表的勘误、撤稿通知或扩展论文可用 `work_relations` 登记有向关系及审核状态。人工录入时先核对有效作品编号，保存原判断和依据。
- 视图直接反映新数据。在线检索优先按单篇 `paper_id` 过滤，全库统计在低负载时执行。默认不开放新访问权限。

## 验证与回退

在已安装上述 SQL 的隔离测试库运行 `check-transfer.sql` 和 `check-editions.sql`，使用 `ON_ERROR_STOP=1`。两份测试仅用合成记录，结束自动回滚。验证资产移动、发行优先级、跳号、撤回、勘误、解析归属和历史文件隔离。

回退时先让调用方停用查询视图，保留人工裁决和关系。若新增触发器有问题，在变更窗口执行 `DROP TRIGGER IF EXISTS qatlas_asset_transfer_v1 ON public.paper_assets` 并暂停资产合并，原触发器仍保留。重新查询指针差异。已修复的数据独立于触发器，回退程序时保留正确指针。只有核实错误且当前值仍与写入清单一致时才按备份回填，不能把其他论文的资产设为默认。不要清空整个 schema 或移动评论锚点。
