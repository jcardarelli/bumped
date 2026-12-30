import { Navigate, Route, Routes } from "react-router-dom";
import RestaurantListPage from "./pages/RestaurantListPage";
import RestaurantDetailPage from "./pages/RestaurantDetailPage";

// Client-side routes mirror the Go server's page structure without colliding
// with its /api/v1/* namespace: "/" is the list page, "/restaurants/:id" the
// detail page (the Go server serves those at /api/v1/restaurant/{id}).
export default function App() {
  return (
    // Shared page chrome: mirrors the templates' body styling (system font,
    // centered 72rem column with padding) so both pages keep parity.
    <div className="mx-auto max-w-[72rem] px-4 py-8 text-neutral-900">
      <Routes>
        <Route path="/" element={<RestaurantListPage />} />
        <Route path="/restaurants/:id" element={<RestaurantDetailPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </div>
  );
}
