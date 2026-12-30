import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import type { components } from "../api/schema";
import { client } from "../api/client";
import { safeUrl } from "../lib/url";

type Restaurant = components["schemas"]["Restaurant"];
type Photo = components["schemas"]["RestaurantPhoto"];
type Review = components["schemas"]["RestaurantReview"];
type Metadata = components["schemas"]["RestaurantMetadata"];

// Mirrors templates/restaurant.tmpl section-for-section. The restaurant comes
// from the detail endpoint; collected data (photos/reviews/metadata) lives on
// its own JSON subresources, exactly like the typed rows the Go template uses.
export default function RestaurantDetailPage() {
  const { id } = useParams();
  const [restaurant, setRestaurant] = useState<Restaurant | null>(null);
  const [photos, setPhotos] = useState<Photo[]>([]);
  const [reviews, setReviews] = useState<Review[]>([]);
  const [metadatas, setMetadatas] = useState<Metadata[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!id) return;
    setError(null);
    Promise.all([
      client.GET("/api/v1/restaurant/{id}", { params: { path: { id: Number(id) } } }),
      client.GET("/api/v1/restaurant/{id}/photos", { params: { path: { id: Number(id) } } }),
      client.GET("/api/v1/restaurant/{id}/reviews", { params: { path: { id: Number(id) } } }),
      client.GET("/api/v1/restaurant/{id}/metadata", { params: { path: { id: Number(id) } } }),
    ])
      .then(([detail, photoList, reviewList, metadataList]) => {
        if (!detail.response.ok) {
          setError(
            detail.response.status === 404
              ? "Restaurant not found."
              : `Could not load restaurant (${detail.response.status}).`,
          );
          return;
        }
        // The spec documents two 200 representations, so the generated
        // union includes the HTML string; we always request JSON.
        setRestaurant(typeof detail.data === "object" && detail.data !== null ? detail.data : null);
        setPhotos(Array.isArray(photoList.data) ? photoList.data : []);
        setReviews(Array.isArray(reviewList.data) ? reviewList.data : []);
        setMetadatas(Array.isArray(metadataList.data) ? metadataList.data : []);
      })
      .catch((err) => setError(String(err)));
  }, [id]);

  if (error) {
    return (
      <>
        <p className="mb-4">
          <BackLink />
        </p>
        <p role="alert" className="text-red-700">{error}</p>
      </>
    );
  }
  if (!restaurant) return <p>Loading…</p>;

  return (
    <>
      <p className="mb-4">
        <BackLink />
      </p>
      <header className="mb-6">
        <h1 className="text-3xl font-bold">
          {safeUrl(restaurant.website) ? (
            <a
              href={safeUrl(restaurant.website)!}
              target="_blank"
              rel="noopener noreferrer"
              className="text-blue-700 hover:text-blue-900"
            >
              {restaurant.name}
            </a>
          ) : (
            restaurant.name
          )}
        </h1>
        <p className="text-neutral-600">
          {restaurant.address}
          {restaurant.state ? `, ${restaurant.state}` : ""}
        </p>
      </header>
      <Section title="Chef">
        <p>{restaurant.chef}</p>
      </Section>
      {restaurant.hours && (
        <Section title="Hours">
          <p>{restaurant.hours}</p>
        </Section>
      )}
      {(restaurant.staff ?? []).length > 0 && (
        <Section title="Staff">
          <ul className="list-disc pl-5">
            {(restaurant.staff ?? []).map((person) => (
              <li key={person}>{person}</li>
            ))}
          </ul>
        </Section>
      )}
      {photos.length > 0 && (
        <Section title="Photos">
          <ul className="flex flex-wrap gap-3">
            {photos.map((photo) => (
              <li key={photo.id} className="w-48">
                <a
                  href={`/api/v1/photo/${photo.id}/image`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <img
                    src={`/api/v1/photo/${photo.id}/image`}
                    alt={photo.caption || `${restaurant.name} photo`}
                    loading="lazy"
                    className="h-36 w-full rounded object-cover"
                  />
                </a>
                {photo.caption && (
                  <span className="text-sm text-neutral-600">{photo.caption}</span>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}
      {(restaurant.menus ?? []).length > 0 && (
        <Section title="Menus">
          <ul className="list-disc pl-5">
            {(restaurant.menus ?? []).map((menu) => (
              <li key={menu}>{menu}</li>
            ))}
          </ul>
        </Section>
      )}
      {reviews.length > 0 && (
        <Section title="Reviews">
          {reviews.map((review) => (
            <article key={review.id} className="mb-4 rounded border border-neutral-200 p-3">
              <header>
                <strong>{review.author}</strong>
                {review.rating ? ` · ${review.rating}/5` : ""}
              </header>
              <p className="mt-1">{review.body}</p>
              {review.source_url && (
                <p className="mt-1 text-sm">
                  {safeUrl(review.source_url) ? (
                    <a
                      href={safeUrl(review.source_url)!}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="text-blue-700 underline hover:text-blue-900"
                    >
                      Source
                    </a>
                  ) : (
                    // Unsafe or unparseable: show the value as inert text.
                    <span className="break-all text-neutral-500">{review.source_url}</span>
                  )}
                </p>
              )}
            </article>
          ))}
        </Section>
      )}
      {metadatas.length > 0 && (
        <Section title="Details">
          <dl>
            {metadatas.map((meta) => (
              <MetadataPair key={meta.id} meta={meta} />
            ))}
          </dl>
        </Section>
      )}
      <Section title="About">
        <p>{restaurant.info}</p>
        <p className="mt-1 text-neutral-600">{restaurant.stars} Michelin Stars</p>
      </Section>
    </>
  );
}

function BackLink() {
  return (
    <Link to="/" className="text-blue-700 underline hover:text-blue-900">
      &larr; All restaurants
    </Link>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="mb-6">
      <h2 className="mb-1 text-xl font-semibold">{title}</h2>
      {children}
    </section>
  );
}

function MetadataPair({ meta }: { meta: Metadata }) {
  return (
    <>
      <dt className="font-semibold">{meta.key}</dt>
      <dd className="mb-2 ml-0 text-neutral-700">{meta.value}</dd>
    </>
  );
}
