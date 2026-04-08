import Foundation

struct Dashboard {
    let cpu: CPUModel

    func render() -> String {
        formatCPU(cpu)
    }
}
