import { stripeWebhook } from "../../cloud/lib/handlers";

export function POST(req: Request): Promise<Response> {
  return stripeWebhook(req, process.env);
}
