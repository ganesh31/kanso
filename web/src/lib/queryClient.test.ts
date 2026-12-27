import { QueryObserver } from "@tanstack/react-query";
import { afterEach, expect, test, vi } from "vite-plus/test";
import { ApiError } from "@/api/fetcher";
import { queryClient } from "./queryClient";

afterEach(() => queryClient.clear());

test.each([
  { label: "HTTP 400", error: new ApiError(400, "Invalid rule"), attempts: 1 },
  { label: "HTTP 429", error: new ApiError(429, "Too many requests"), attempts: 1 },
  { label: "HTTP 502", error: new ApiError(502, "Bad gateway"), attempts: 4 },
  { label: "network error", error: new TypeError("Network request failed"), attempts: 4 },
])("$label uses $attempts attempt(s)", async ({ label, error, attempts }) => {
  const queryFn = vi.fn(async () => {
    throw error;
  });
  const observer = new QueryObserver(queryClient, { queryKey: [label], queryFn, retryDelay: 0 });
  const result = await observer.refetch();

  expect(result.error).toBe(error);
  expect(queryFn).toHaveBeenCalledTimes(attempts);
});
