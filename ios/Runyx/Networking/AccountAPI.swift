import Foundation

/// Runyx Pro (internal/account on the PC): the optional subscription for
/// the cloud services. Local use stays free with no account. The phone
/// only reads the PC's account; signing in and subscribing happen on
/// the PC (the daemon refuses them from a phone).
struct AccountStatus: Decodable {
    let enabled: Bool
    let signedIn: Bool
    let email: String?
    let plan: String
    let features: [String]?
    let renewsAt: String?
    let error: String?

    enum CodingKeys: String, CodingKey {
        case enabled, email, plan, features, error
        case signedIn = "signed_in"
        case renewsAt = "renews_at"
    }
}

struct CloudPlanFeature: Decodable, Hashable {
    let id: String
    let label: String
    let description: String
}

struct CloudPlan: Decodable, Identifiable, Hashable {
    let id: String
    let name: String
    let monthlyCents: Int
    let features: [CloudPlanFeature]

    enum CodingKeys: String, CodingKey {
        case id, name, features
        case monthlyCents = "monthly_cents"
    }

    /// "Gratuit", "12 €/mois", "9,99 €/mois" (same as web formatPrice).
    var priceLabel: String {
        if monthlyCents == 0 { return "Gratuit" }
        if monthlyCents % 100 == 0 { return "\(monthlyCents / 100) €/mois" }
        return String(format: "%d,%02d €/mois", monthlyCents / 100, monthlyCents % 100)
    }
}

extension RunyxClient {
    func accountStatus() async throws -> AccountStatus {
        let data = try await send("/api/runyx/account", method: "GET")
        return try JSONDecoder().decode(AccountStatus.self, from: data)
    }

    func accountPlans() async throws -> [CloudPlan] {
        let data = try await send("/api/runyx/account/plans", method: "GET")
        struct Body: Decodable { let plans: [CloudPlan] }
        return try JSONDecoder().decode(Body.self, from: data).plans
    }
}
