-- Live projection over registry schema 11. No application restart, new
-- credential, copied PDF, version bump or parser job is required. Install
-- under the registry owner. The schema is private to that role by default.
CREATE SCHEMA IF NOT EXISTS qatlas_editions;
REVOKE ALL ON SCHEMA qatlas_editions FROM PUBLIC;

-- Facts that cannot be inferred from the catalogue. Withdrawals affect one
-- edition only. Keep the operator's evidence, including the exact PDF hash.
CREATE TABLE IF NOT EXISTS qatlas_editions.review (
    paper_id text NOT NULL REFERENCES public.papers(paper_id),
    edition_key text NOT NULL CHECK (edition_key <> ''),
    decision text NOT NULL CHECK (decision IN ('verified','withdrawn','retracted','superseded','disputed')),
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence)='object' AND evidence <> '{}'::jsonb),
    reviewed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (paper_id,edition_key)
);

-- Accepted manuscripts, publisher corrections and distinct publisher
-- revisions need not overwrite the legacy single published asset.
CREATE TABLE IF NOT EXISTS qatlas_editions.curated (
    paper_id text NOT NULL REFERENCES public.papers(paper_id),
    edition_key text NOT NULL CHECK (edition_key ~ '^curated:[a-zA-Z0-9._-]+$'),
    kind text NOT NULL CHECK (kind IN ('accepted','published','corrected','preprint','other')),
    doi text,
    issued_on date,
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence)='object' AND evidence <> '{}'::jsonb),
    PRIMARY KEY (paper_id,edition_key)
);

CREATE TABLE IF NOT EXISTS qatlas_editions.curated_sources (
    paper_id text NOT NULL,
    edition_key text NOT NULL,
    source_id text NOT NULL,
    PRIMARY KEY (paper_id,edition_key,source_id),
    FOREIGN KEY (paper_id,edition_key) REFERENCES qatlas_editions.curated(paper_id,edition_key),
    FOREIGN KEY (paper_id,source_id) REFERENCES public.paper_sources(paper_id,source_id)
);

-- Separate works (correction, retraction, extension) remain independent.
-- A candidate is never a reason to merge papers or change a current pointer.
CREATE TABLE IF NOT EXISTS qatlas_editions.work_relations (
    from_paper text NOT NULL REFERENCES public.papers(paper_id),
    to_paper text NOT NULL REFERENCES public.papers(paper_id),
    relation text NOT NULL CHECK (relation IN ('extends','corrects','retracts','related','possible_duplicate')),
    decision text NOT NULL DEFAULT 'candidate' CHECK (decision IN ('candidate','confirmed','rejected')),
    evidence jsonb NOT NULL CHECK (jsonb_typeof(evidence)='object' AND evidence <> '{}'::jsonb),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CHECK (from_paper<>to_paper),
    PRIMARY KEY (from_paper,to_paper,relation)
);

-- A retained merged alias sometimes owns the unique papers.arxiv_id.
-- Use its surviving identity only when the choice is unambiguous.
CREATE OR REPLACE VIEW qatlas_editions.assets AS
SELECT a.paper_id, a.asset_id, a.pdf_path, a.pdf_sha256, a.mineru_md_path, a.arxiv_version,
       CASE WHEN a.source='arxiv' AND ar.id IS NOT NULL
            THEN 'arxiv:'||ar.id||'v'||a.arxiv_version
            WHEN pub.id IS NOT NULL THEN 'doi:'||pub.id
            ELSE 'asset:'||a.asset_id END AS edition_key,
       CASE WHEN a.source='arxiv' THEN 'preprint'
            WHEN pub.id IS NOT NULL THEN 'published' ELSE 'unclassified' END AS kind,
       pub.id AS doi
FROM public.paper_assets a
JOIN public.papers p USING (paper_id)
CROSS JOIN LATERAL (
    SELECT coalesce(p.arxiv_id, (
        SELECT min(substr(i.identity_key,7)) FROM public.paper_identities i
        WHERE i.paper_id=p.paper_id AND i.kind='arxiv' HAVING count(*)=1
    )) AS id
) ar
LEFT JOIN LATERAL (
    SELECT min(d.id) AS id
    FROM (
        SELECT substr(i.identity_key,5) AS id FROM public.paper_identities i
        WHERE i.paper_id=a.paper_id AND i.kind='doi'
          AND i.identity_key NOT LIKE 'doi:10.48550/arxiv.%'
    ) d
    WHERE a.source='published' AND (
        -- The legacy key escapes slashes in DOI suffixes with "__". Match
        -- against the exact encoded identity, never decode a guessed DOI.
        a.pdf_path='doi/'||split_part(d.id,'/',1)||'/'||
           replace(substr(d.id,strpos(d.id,'/')+1),'/','__')||'.pdf'
        OR EXISTS (
            SELECT 1 FROM public.paper_sources s
            WHERE s.paper_id=a.paper_id AND s.objstore_key=a.pdf_path
              AND s.origin='doi:'||d.id AND s.sha256=a.pdf_sha256
        ))
    HAVING count(*)=1
) pub ON a.source='published'
WHERE p.status NOT LIKE 'merged_into:%';

-- Match the immutable source by scoped object/import identity. A nonempty
-- conflicting hash, ambiguous match or unproven origin stays a separate item.
CREATE OR REPLACE VIEW qatlas_editions.edition_sources AS
SELECT s.paper_id,
       CASE WHEN m.n=1 AND m.bound_key IS NOT NULL THEN m.bound_key
            WHEN m.n=0 AND inferred.key IS NOT NULL THEN inferred.key
            ELSE 'source:'||s.source_id END AS edition_key,
       s.source_id, s.sha256 AS pdf_sha256, s.objstore_key,
       CASE WHEN m.n=1 AND m.bound_key IS NOT NULL THEN 'asset' WHEN m.n=0 AND inferred.key IS NOT NULL
            THEN 'identity' ELSE 'unclassified' END AS basis
FROM public.paper_sources s
JOIN public.papers p USING (paper_id)
CROSS JOIN LATERAL (
    SELECT count(*) AS n,
           min(a.edition_key) FILTER (WHERE a.pdf_sha256 IS NULL OR a.pdf_sha256=s.sha256) AS bound_key
    FROM qatlas_editions.assets a
    WHERE a.paper_id=s.paper_id AND (a.pdf_path=s.objstore_key OR EXISTS (
        SELECT 1 FROM public.paper_source_imports i
        WHERE i.paper_id=s.paper_id AND i.source_id=s.source_id
          AND i.legacy_key='pdf/'||a.pdf_path))
) m
LEFT JOIN LATERAL (
    SELECT CASE WHEN s.origin ~ '^arxiv:v[1-9][0-9]{0,7}$' AND p.arxiv_id IS NOT NULL
                     THEN 'arxiv:'||p.arxiv_id||substr(s.origin,7)
                WHEN s.origin ~ '^arxiv:.+v[1-9][0-9]{0,7}$'
                     AND split_part(s.origin,':',2)=p.arxiv_id||substring(s.origin FROM 'v[0-9]+$')
                     THEN s.origin
                WHEN s.origin LIKE 'doi:%' AND s.origin NOT LIKE 'doi:10.48550/arxiv.%'
                     AND EXISTS (SELECT 1 FROM public.paper_identities i
                          WHERE i.paper_id=s.paper_id AND i.kind='doi' AND i.identity_key=s.origin)
                     THEN s.origin END AS key
) inferred ON true
WHERE p.status NOT LIKE 'merged_into:%'
UNION ALL
SELECT c.paper_id,c.edition_key,s.source_id,s.sha256,s.objstore_key,'curated'
FROM qatlas_editions.curated_sources c
JOIN public.paper_sources s USING(paper_id,source_id)
JOIN public.papers p USING(paper_id)
WHERE p.status NOT LIKE 'merged_into:%';

-- Produce one edition for each known arXiv revision, publisher asset, or
-- source-only document. A bibliographic DOI alone is a candidate, never
-- evidence that a publisher PDF is available.
CREATE OR REPLACE VIEW qatlas_editions.paper_editions AS
WITH facts AS (
    SELECT a.paper_id, a.edition_key, a.kind, a.asset_id, a.arxiv_version AS version_no,
           a.doi, a.mineru_md_path IS NOT NULL AS legacy_md, 'asset'::text AS basis
    FROM qatlas_editions.assets a
    UNION ALL
    SELECT i.paper_id,
           CASE WHEN i.kind='arxiv_version' THEN 'arxiv:'||substr(i.identity_key,15) ELSE i.identity_key END,
           CASE WHEN i.kind='arxiv_version' THEN 'preprint' ELSE 'publication_candidate' END,
           NULL, CASE WHEN i.kind='arxiv_version' THEN substring(i.identity_key FROM 'v([0-9]{1,8})$')::int END,
           CASE WHEN i.kind='doi' THEN substr(i.identity_key,5) END, false,'identity'
    FROM public.paper_identities i JOIN public.papers p USING(paper_id)
    WHERE p.status NOT LIKE 'merged_into:%' AND
       ((i.kind='arxiv_version' AND i.identity_key ~ '^arxiv_version:.+v[1-9][0-9]{0,7}$')
        OR (i.kind='doi' AND i.identity_key NOT LIKE 'doi:10.48550/arxiv.%'))
    UNION ALL
    SELECT s.paper_id,s.edition_key,
           CASE WHEN s.edition_key LIKE 'arxiv:%' THEN 'preprint'
                WHEN s.edition_key LIKE 'doi:%' THEN 'doi_source' ELSE 'unclassified' END,
           NULL,CASE WHEN s.edition_key LIKE 'arxiv:%' THEN substring(s.edition_key FROM 'v([0-9]{1,8})$')::int END,
           CASE WHEN s.edition_key LIKE 'doi:%' THEN substr(s.edition_key,5) END,false,'source'
    FROM qatlas_editions.edition_sources s WHERE s.basis IN ('identity','unclassified')
    UNION ALL
    SELECT c.paper_id,c.edition_key,c.kind,NULL,NULL,c.doi,false,'curated'
    FROM qatlas_editions.curated c JOIN public.papers p USING(paper_id)
    WHERE p.status NOT LIKE 'merged_into:%'
), unique_facts AS (
    SELECT DISTINCT ON (paper_id,edition_key) *
    FROM facts
    ORDER BY paper_id,edition_key,CASE basis WHEN 'asset' THEN 0 WHEN 'source' THEN 1 ELSE 2 END,asset_id
)
SELECT u.*,coalesce(r.decision,'unreviewed') AS decision,r.evidence
FROM unique_facts u LEFT JOIN qatlas_editions.review r USING(paper_id,edition_key);

-- A bundle registration only proves a revision was published. Storage and
-- hash checks still run when serving its bytes. No legacy path counts as JSON.
CREATE OR REPLACE VIEW qatlas_editions.reading_sources AS
SELECT es.paper_id,es.edition_key,es.source_id,es.pdf_sha256,
       b.revision_id,b.manifest_key,b.created_at AS parsed_at,b.is_current
FROM qatlas_editions.edition_sources es
JOIN LATERAL (
    SELECT pb.revision_id,pb.manifest_key,r.created_at,r.is_current
    FROM public.parse_bundles pb
    JOIN public.parse_revisions r USING(paper_id,source_id,revision_id)
    WHERE pb.paper_id=es.paper_id AND pb.source_id=es.source_id
      AND pb.source_pdf_sha256=es.pdf_sha256
    ORDER BY r.is_current DESC,r.created_at DESC,r.revision_id DESC LIMIT 1
) b ON true;

-- The three choices are independent. Use the same row for the reading
-- edition and its source/revision pins. A verified, explicitly curated
-- correction supersedes an ordinary publisher asset. Never prefer a DOI
-- candidate solely because it exists in the work metadata.
CREATE OR REPLACE VIEW qatlas_editions.paper_version_choices AS
WITH options AS (
    SELECT e.paper_id,e.edition_key,e.kind,e.version_no,e.decision,e.legacy_md,
           CASE WHEN e.decision IN ('withdrawn','retracted','disputed','superseded')
                THEN NULL
                WHEN e.kind='corrected' THEN 1
                WHEN e.kind='published' THEN 2
                WHEN e.kind IN ('publication_candidate','doi_source') AND e.decision='verified' THEN 2
                WHEN e.kind='accepted' THEN 3
                WHEN e.kind='preprint' THEN 4
           END AS priority,
           rs.source_id,rs.revision_id,rs.is_current,rs.parsed_at
    FROM qatlas_editions.paper_editions e
    LEFT JOIN qatlas_editions.reading_sources rs USING(paper_id,edition_key)
), ranked AS (
    SELECT *,
      row_number() OVER (PARTITION BY paper_id ORDER BY
        (revision_id IS NOT NULL AND decision NOT IN ('withdrawn','retracted','disputed','superseded')) DESC,
        priority,version_no DESC NULLS LAST,is_current DESC NULLS LAST,parsed_at DESC NULLS LAST,
        edition_key,source_id,revision_id) AS read_rank
    FROM options
)
SELECT paper_id,
   (array_agg(edition_key ORDER BY priority,version_no DESC NULLS LAST,edition_key)
      FILTER (WHERE priority IS NOT NULL))[1] AS citation_edition,
   (array_agg(edition_key ORDER BY version_no DESC NULLS LAST,edition_key)
      FILTER (WHERE kind='preprint' AND priority IS NOT NULL))[1] AS latest_preprint,
   max(edition_key) FILTER (WHERE read_rank=1 AND revision_id IS NOT NULL
       AND decision NOT IN ('withdrawn','retracted','disputed','superseded')) AS reading_edition,
   max(source_id) FILTER (WHERE read_rank=1 AND revision_id IS NOT NULL
       AND decision NOT IN ('withdrawn','retracted','disputed','superseded')) AS reading_source_id,
   max(revision_id) FILTER (WHERE read_rank=1 AND revision_id IS NOT NULL
       AND decision NOT IN ('withdrawn','retracted','disputed','superseded')) AS reading_revision_id,
   (array_agg(edition_key ORDER BY priority,version_no DESC NULLS LAST,edition_key)
      FILTER (WHERE legacy_md AND priority IS NOT NULL))[1] AS legacy_md_candidate
FROM ranked GROUP BY paper_id;

-- Order only versions of the same arXiv identifier. Gaps mean "previous
-- known revision", not that an intermediate revision never existed.
CREATE OR REPLACE VIEW qatlas_editions.preprint_history AS
SELECT paper_id,edition_key,version_no,decision,
    lag(edition_key) OVER (PARTITION BY paper_id,regexp_replace(edition_key,'v[0-9]+$','')
        ORDER BY version_no) AS previous_known_edition
FROM qatlas_editions.paper_editions
WHERE kind='preprint' AND edition_key LIKE 'arxiv:%';

COMMENT ON VIEW qatlas_editions.paper_editions IS
    'One row per work/edition. A publication_candidate is a metadata clue, not proof of publication.';
COMMENT ON VIEW qatlas_editions.paper_version_choices IS
    'Cite, latest preprint and parsed reading target. Null reading target means no eligible published parse. Legacy files are unverified.';

-- Navigation edges only. A shared catalogue work is evidence for a
-- pairing, not proof that the preprint bytes are the version of record.
CREATE OR REPLACE VIEW qatlas_editions.edition_links AS
SELECT h.paper_id,h.edition_key AS from_edition,h.previous_known_edition AS to_edition,
       'revision_of'::text AS relation, 'arxiv_number'::text AS basis
FROM qatlas_editions.preprint_history h
WHERE h.previous_known_edition IS NOT NULL
UNION ALL
SELECT c.paper_id,c.latest_preprint,c.citation_edition,'publication_for_work','registry'
FROM qatlas_editions.paper_version_choices c
WHERE c.latest_preprint IS NOT NULL AND c.citation_edition LIKE 'doi:%';

-- Two independently classified assets can be byte-for-byte identical. A
-- publisher DOI can still be recommended, but this is not proof of a
-- separate typeset file. Keep both edition keys and their original assets.
CREATE OR REPLACE VIEW qatlas_editions.shared_pdf AS
SELECT pub.paper_id, pub.edition_key AS publication, pre.edition_key AS preprint,
       pub.asset_id AS publication_asset, pre.asset_id AS preprint_asset, pub.pdf_sha256
FROM qatlas_editions.assets pub
JOIN qatlas_editions.assets pre ON pre.paper_id=pub.paper_id
   AND pre.pdf_sha256=pub.pdf_sha256 AND pre.kind='preprint'
WHERE pub.kind='published' AND pub.pdf_sha256 ~ '^[0-9a-f]{64}$';
