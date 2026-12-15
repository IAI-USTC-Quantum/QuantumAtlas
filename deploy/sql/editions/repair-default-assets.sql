-- Supply the exact previously reviewed set as a temporary table
-- reviewed_defaults(paper_id text PRIMARY KEY, before_id bigint, expected_id bigint).
-- Refuse a changed plan. Never modify the asset bytes or an alias.
DO $repair$
DECLARE n bigint;
BEGIN
    PERFORM 1 FROM public.papers p JOIN pg_temp.reviewed_defaults d USING (paper_id)
    ORDER BY p.paper_id FOR UPDATE OF p;

    IF EXISTS (
        (TABLE pg_temp.reviewed_defaults EXCEPT TABLE public.qatlas_default_asset_drift)
        UNION ALL
        (TABLE public.qatlas_default_asset_drift EXCEPT TABLE pg_temp.reviewed_defaults)
    ) THEN RAISE EXCEPTION 'default asset plan changed, review again'; END IF;

    UPDATE public.papers p SET default_asset_id = d.expected_id
    FROM pg_temp.reviewed_defaults d
    WHERE d.paper_id = p.paper_id AND p.default_asset_id IS NOT DISTINCT FROM d.before_id
      AND (d.expected_id IS NULL OR EXISTS (
          SELECT 1 FROM public.paper_assets a WHERE a.asset_id = d.expected_id AND a.paper_id = p.paper_id
      ));
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n <> (SELECT count(*) FROM pg_temp.reviewed_defaults)
       OR EXISTS (SELECT 1 FROM public.qatlas_default_asset_drift) THEN
       RAISE EXCEPTION 'default asset postcondition failed';
    END IF;
    RAISE NOTICE 'reconciled % default pointers', n;
END;
$repair$;
