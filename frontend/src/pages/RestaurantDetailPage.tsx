import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import type { components } from "../api/schema";
import { client } from "../api/client";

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
        <p>
          <Link to="/">&larr; All restaurants</Link>
        </p>
        <p role="alert">{error}</p>
      </>
    );
  }
  if (!restaurant) return <p>Loading…</p>;

  return (
    <>
      <p>
        <Link to="/">&larr; All restaurants</Link>
      </p>
      <header>
        <h1>
          {restaurant.website ? (
            <a href={restaurant.website} target="_blank" rel="noopener noreferrer">
              {restaurant.name}
            </a>
          ) : (
            restaurant.name
          )}
        </h1>
        <p>
          {restaurant.address}
          {restaurant.state ? `, ${restaurant.state}` : ""}
        </p>
      </header>
      <div>
        <h2>Chef</h2>
        <p>{restaurant.chef}</p>
      </div>
      {restaurant.hours && (
        <div>
          <h2>Hours</h2>
          <p>{restaurant.hours}</p>
        </div>
      )}
      {(restaurant.staff ?? []).length > 0 && (
        <div>
          <h2>Staff</h2>
          <ul>
            {(restaurant.staff ?? []).map((person) => (
              <li key={person}>{person}</li>
            ))}
          </ul>
        </div>
      )}
      {photos.length > 0 && (
        <div>
          <h2>Photos</h2>
          <ul className="gallery">
            {photos.map((photo) => (
              <li key={photo.id}>
                <a
                  href={`/api/v1/photo/${photo.id}/image`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <img
                    src={`/api/v1/photo/${photo.id}/image`}
                    alt={photo.caption || `${restaurant.name} photo`}
                    loading="lazy"
                  />
                </a>
                {photo.caption && <span>{photo.caption}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {(restaurant.menus ?? []).length > 0 && (
        <div>
          <h2>Menus</h2>
          <ul>
            {(restaurant.menus ?? []).map((menu) => (
              <li key={menu}>{menu}</li>
            ))}
          </ul>
        </div>
      )}
      {reviews.length > 0 && (
        <div>
          <h2>Reviews</h2>
          {reviews.map((review) => (
            <article key={review.id}>
              <header>
                <strong>{review.author}</strong>
                {review.rating ? ` · ${review.rating}/5` : ""}
              </header>
              <p>{review.body}</p>
              {review.source_url && (
                <p>
                  <a href={review.source_url} target="_blank" rel="noopener noreferrer">
                    Source
                  </a>
                </p>
              )}
            </article>
          ))}
        </div>
      )}
      {metadatas.length > 0 && (
        <div>
          <h2>Details</h2>
          <dl>
            {metadatas.map((meta) => (
              <MetadataPair key={meta.id} meta={meta} />
            ))}
          </dl>
        </div>
      )}
      <div>
        <h2>About</h2>
        <p>{restaurant.info}</p>
        <p>{restaurant.stars} Michelin Stars</p>
      </div>
    </>
  );
}

function MetadataPair({ meta }: { meta: Metadata }) {
  return (
    <>
      <dt>{meta.key}</dt>
      <dd>{meta.value}</dd>
    </>
  );
}
