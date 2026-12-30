import { revenueCatWebhook } from "../../cloud/lib/handlers";

export function POST(req: Request): Promise<Response> {
  return revenueCatWebhook(req, process.env);
}
