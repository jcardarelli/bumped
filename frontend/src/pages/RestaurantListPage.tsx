import { useCallback, useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import type { components } from "../api/schema";
import { client } from "../api/client";

type Restaurant = components["schemas"]["Restaurant"];

// Editable copy of a row's scalar fields, mirroring the Go template's inline
// update controls (updateName/updateStars/updateChef/updateAddress).
type RowDraft = Pick<Restaurant, "name" | "stars" | "chef" | "address">;

export default function RestaurantListPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const query = searchParams.get("q") ?? "";

  const [restaurants, setRestaurants] = useState<Restaurant[] | null>(null);
  const [drafts, setDrafts] = useState<Record<number, RowDraft>>({});
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // Controlled mirror of the URL's q so the field always shows what will be
  // searched; submitting commits it to the URL, which drives the fetch.
  const [searchText, setSearchText] = useState(query);

  // load takes an optional AbortSignal so a superseded query (rapid resubmit,
  // back/forward navigation) can never overwrite results with a stale
  // response; every setState after the await re-checks aborted.
  const load = useCallback(async (signal?: AbortSignal) => {
    setError(null);
    const { response, data } = query
      ? await client.GET("/api/v1/restaurants/search", {
          params: { query: { q: query } },
          signal,
        })
      : await client.GET("/api/v1/restaurants", { signal });
    if (signal?.aborted) return;
    if (!response.ok || !Array.isArray(data)) {
      setError(`Could not load restaurants (${response.status}).`);
      setRestaurants([]);
      return;
    }
    setRestaurants(data);
    setDrafts(
      Object.fromEntries(
        data.map((r) => [
          r.id,
          { name: r.name, stars: r.stars, chef: r.chef, address: r.address },
        ]),
      ),
    );
  }, [query]);

  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).catch((err) => {
      if (!controller.signal.aborted) setError(String(err));
    });
    return () => controller.abort();
  }, [load]);

  const setDraft = (id: number, field: keyof RowDraft, value: string | number) =>
    setDrafts((prev) => ({ ...prev, [id]: { ...prev[id], [field]: value } }));

  const update = async (r: Restaurant) => {
    setBusy(true);
    setError(null);
    const draft = drafts[r.id];
    const { response } = await client.PATCH("/api/v1/restaurant/update/{id}", {
      params: { path: { id: r.id } },
      body: { name: draft.name, stars: draft.stars, chef: draft.chef, address: draft.address },
    });
    setBusy(false);
    if (!response.ok) {
      setError(`Update failed for ${draft.name} (${response.status}).`);
      return;
    }
    await load();
  };

  const remove = async (r: Restaurant) => {
    if (!window.confirm("Delete this restaurant?")) return;
    setBusy(true);
    setError(null);
    // DELETE answers with HTML even for JSON clients, so bypass the typed
    // parser and just check the status.
    const res = await fetch(`/api/v1/restaurant/delete/${r.id}`, {
      method: "DELETE",
      headers: { Accept: "application/json" },
    });
    setBusy(false);
    if (!res.ok) {
      setError(`Delete failed for ${r.name} (${res.status}).`);
      return;
    }
    await load();
  };

  const searching = query !== "";

  return (
    <>
      <h1 className="mb-4 text-3xl font-bold">
        {searching ? "Search Results" : "Restaurants List"}
      </h1>
      <form
        role="search"
        className="mb-4 flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const input = searchText.trim();
          setSearchText(input);
          setSearchParams(input ? { q: input } : {});
        }}
      >
        <input
          type="search"
          name="q"
          value={searchText}
          onChange={(e) => setSearchText(e.target.value)}
          placeholder="Search restaurants"
          aria-label="Search restaurants"
          className="w-full rounded border border-neutral-300 px-2 py-1"
        />
        <button
          type="submit"
          className="cursor-pointer rounded border border-neutral-400 bg-neutral-100 px-3 py-1 hover:bg-neutral-200"
        >
          Search
        </button>
      </form>
      {searching && (
        <p className="mb-3 text-sm text-neutral-600">
          {restaurants?.length === 1 ? "1 result" : `${restaurants?.length ?? 0} results`}{" "}
          for &ldquo;{query}&rdquo;
        </p>
      )}
      {error && <p role="alert" className="mb-3 text-red-700">{error}</p>}
      <table className="w-full border-collapse">
        <thead>
          <tr>
            <th scope="col" className="border-b border-neutral-300 p-2 text-left">Name</th>
            <th scope="col" className="border-b border-neutral-300 p-2 text-left">Stars</th>
            <th scope="col" className="border-b border-neutral-300 p-2 text-left">Chef</th>
            <th scope="col" className="border-b border-neutral-300 p-2 text-left">Address</th>
            <th scope="col" className="border-b border-neutral-300 p-2 text-left">Actions</th>
          </tr>
        </thead>
        <tbody>
          {(restaurants ?? []).map((r) => {
            const draft = drafts[r.id];
            return (
              <tr key={r.id}>
                <td className="border-b border-neutral-300 p-2">
                  <input
                    type="text"
                    value={draft?.name ?? ""}
                    onChange={(e) => setDraft(r.id, "name", e.target.value)}
                    aria-label="Name"
                    className="w-full rounded border border-neutral-300 px-2 py-1"
                  />
                </td>
                <td className="border-b border-neutral-300 p-2">
                  <input
                    type="number"
                    min={0}
                    max={3}
                    value={draft?.stars ?? 0}
                    onChange={(e) => setDraft(r.id, "stars", Number(e.target.value))}
                    aria-label="Stars"
                    className="w-full rounded border border-neutral-300 px-2 py-1"
                  />
                </td>
                <td className="border-b border-neutral-300 p-2">
                  <input
                    type="text"
                    value={draft?.chef ?? ""}
                    onChange={(e) => setDraft(r.id, "chef", e.target.value)}
                    aria-label="Chef"
                    className="w-full rounded border border-neutral-300 px-2 py-1"
                  />
                </td>
                <td className="border-b border-neutral-300 p-2">
                  <input
                    type="text"
                    value={draft?.address ?? ""}
                    onChange={(e) => setDraft(r.id, "address", e.target.value)}
                    aria-label="Address"
                    className="w-full rounded border border-neutral-300 px-2 py-1"
                  />
                </td>
                <td className="border-b border-neutral-300 p-2 whitespace-nowrap">
                  <Link
                    to={`/restaurants/${r.id}`}
                    className="mr-1 text-blue-700 underline hover:text-blue-900"
                  >
                    View
                  </Link>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => update(r)}
                    className="mr-1 cursor-pointer rounded border border-neutral-400 bg-neutral-100 px-2 py-1 hover:bg-neutral-200 disabled:opacity-50"
                  >
                    Update
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => remove(r)}
                    className="cursor-pointer rounded border border-red-300 bg-red-50 px-2 py-1 text-red-700 hover:bg-red-100 disabled:opacity-50"
                  >
                    Delete
                  </button>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </>
  );
}