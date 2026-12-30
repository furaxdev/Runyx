import { plans } from "../cloud/lib/handlers";

export function GET(): Response {
  return plans();
}
