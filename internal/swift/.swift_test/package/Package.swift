// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "SwiftFixture",
    products: [
        .library(name: "App", targets: ["App"]),
        .library(name: "Support", targets: ["Support"]),
    ],
    targets: [
        .target(
            name: "App",
            dependencies: ["Support"]
        ),
        .target(name: "Support"),
        .testTarget(
            name: "AppTests",
            dependencies: ["App"]
        ),
    ]
)
