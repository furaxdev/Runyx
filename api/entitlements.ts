import { entitlements } from "../cloud/lib/handlers";

export function GET(req: Request): Promise<Response> {
  return entitlements(req, process.env);
}
