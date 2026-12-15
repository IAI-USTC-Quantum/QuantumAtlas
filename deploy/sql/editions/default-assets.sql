-- Online add-on to registry schema 11. Run as the owner of paper_assets.
-- Install in the same transaction as the initial reconciliation. The
-- original insert/delete/version trigger continues to serve other changes.
CREATE OR REPLACE FUNCTION public.qatlas_transfer_default_asset_v1()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $body$
BEGIN
    -- Serialize moves affecting a common work, using the same lock order.
    PERFORM 1 FROM public.papers
    WHERE paper_id IN (OLD.paper_id, NEW.paper_id)
    ORDER BY paper_id FOR UPDATE;

    UPDATE public.papers p
    SET default_asset_id = (
        SELECT a.asset_id
        FROM public.paper_assets a
        WHERE a.paper_id = p.paper_id
        ORDER BY (a.source = 'published') DESC, a.arxiv_version DESC NULLS LAST, a.asset_id DESC
        LIMIT 1
    )
    WHERE p.paper_id IN (OLD.paper_id, NEW.paper_id);
    RETURN NULL;
END;
$body$;

CREATE OR REPLACE TRIGGER qatlas_asset_transfer_v1
AFTER UPDATE OF paper_id ON public.paper_assets
FOR EACH ROW WHEN (OLD.paper_id IS DISTINCT FROM NEW.paper_id)
EXECUTE FUNCTION public.qatlas_transfer_default_asset_v1();

CREATE OR REPLACE VIEW public.qatlas_default_asset_drift AS
WITH preferred AS (
    SELECT DISTINCT ON (paper_id) paper_id, asset_id
    FROM public.paper_assets
    ORDER BY paper_id, (source = 'published') DESC, arxiv_version DESC NULLS LAST, asset_id DESC
)
SELECT p.paper_id, p.default_asset_id AS before_id, a.asset_id AS expected_id
FROM public.papers p
LEFT JOIN preferred a ON a.paper_id = p.paper_id
WHERE p.default_asset_id IS DISTINCT FROM a.asset_id;
