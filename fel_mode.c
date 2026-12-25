/*
 * fel_mode.c - Enter FEL mode on Allwinner SoCs from Linux
 *
 * Writes the FEL magic value to the appropriate register and triggers
 * a watchdog reset to enter FEL mode.
 * Must be run as root.
 *
 * Supported SoCs:
 *   A20        (sun7i,  0x1651)  - confirmed working
 *   A33/R16    (sun8i,  0x1667)  - FEL addr from BROM source (bsp_for_a33)
 *   H3/H2+    (sun8i,  0x1680)  - FEL addr from vendor u-boot (sun8iw7)
 *   H5        (sun50i, 0x1718)  - same R_PRCM layout as H3
 *   H6        (sun50i, 0x1728)  - RTC base at 0x07000000
 *
 * Usage: fel_mode [-r|--reboot] [-c|--check]
 *
 * License / attribution: free to use. If you use this tool, please credit
 * "Entering FEL mode without opening the case" by jj-0:
 * https://github.com/jj-0/fel_mode_from_linux
 * Modifications or improvements should be reported back to jj-0 on GitHub:
 * https://github.com/jj-0
 */

#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <fcntl.h>
#include <unistd.h>
#include <sys/mman.h>
#include <sys/reboot.h>
#include <errno.h>
#include "devmem_ko.h"

/*
 * SoC identification register
 * Set bit 15 to enable version readout, SoC ID is in upper 16 bits
 *
 * Older SoCs (A20, A33, H3, H5): SRAM controller at 0x01C00000
 * Newer SoCs (H6):                SRAM controller at 0x03000000
 */
#define SUNXI_SRAM_BASE_OLD  0x01C00000
#define SUNXI_SRAM_BASE_NEW  0x03000000
#define SUNXI_SRAM_VER_REG   0x24

/*
 * SoC IDs (from version register >> 16)
 */
#define SOC_ID_A20           0x1651
#define SOC_ID_A33           0x1667  /* also R16, Zuiki z7213 */
#define SOC_ID_H3            0x1680  /* also H2+ */
#define SOC_ID_H5            0x1718
#define SOC_ID_H6            0x1728

/*
 * FEL magic value - same for all supported SoCs
 */
#define FEL_MAGIC            0x5AA5A55A

/*
 * FEL flag register addresses:
 *
 * A20:     Timer GP Register 1 at 0x01C20C00 + 0x124 = 0x01C20D24
 *          (from BROM source bsp_for_a20/common/common.c)
 *
 * A33/R16: R_PRCM RTC GP Register at 0x01F00000 + 0x108 = 0x01F00108
 *          (from BROM source bsp_for_a33/common/common.c)
 *
 * H3:      RTC GP Register 2 at 0x01F00000 + 0x100 + 2*4 = 0x01F00108
 *          (from vendor u-boot arch-sun8iw7/cpu.h)
 *
 * H5:      Same R_PRCM layout as H3 = 0x01F00108
 *
 * H6:      RTC moved to 0x07000000, GP Register 2 = 0x07000108
 */
#define FEL_ADDR_A20         0x01C20D24
#define FEL_ADDR_R_PRCM      0x01F00108  /* A33, H3, H5 */
#define FEL_ADDR_H6          0x07000108

/*
 * Watchdog registers (matching drivers/watchdog/sunxi_wdt.c):
 *
 * A20:       sun4i-style base 0x01C20C90
 *            ctrl=+0x00, cfg/mode=+0x04
 *
 * A33/H3/H5: sun6i-style base 0x01C20CA0
 *            ctrl=+0x10, cfg=+0x14, mode=+0x18
 *
 * H6:        sun6i-style base 0x030090A0
 *            ctrl=+0x10, cfg=+0x14, mode=+0x18
 */
#define WDT_A20_BASE         0x01C20C90
#define WDT_SUN8I_BASE       0x01C20CA0
#define WDT_H6_BASE          0x030090A0

#define WDT_CTRL_RELOAD      ((1 << 0) | (0x0a57 << 1))
#define WDT_MODE_EN          (1 << 0)
#define WDT_TIMEOUT_MASK     0x0F

/*
 * Watchdog types
 */
enum wdt_type {
    WDT_TYPE_A20,   /* sun4i-style: ctrl +0x00, cfg/mode +0x04 */
    WDT_TYPE_SUN8I, /* sun6i-style: ctrl +0x10, cfg +0x14, mode +0x18 */
};

/*
 * SoC descriptor
 */
struct soc_info {
    const char *name;
    uint16_t id;
    uint32_t fel_flag_reg;
    uint32_t wdt_base;
    enum wdt_type wdt_type;
    int use_kernel_reboot;  /* Use reboot() syscall instead of direct watchdog */
};

static const struct soc_info soc_table[] = {
    {
        .name = "A20 (sun7i)",
        .id = SOC_ID_A20,
        .fel_flag_reg = FEL_ADDR_A20,
        .wdt_base = WDT_A20_BASE,
        .wdt_type = WDT_TYPE_A20,
    },
    {
        .name = "A33/R16 (sun8i)",
        .id = SOC_ID_A33,
        .fel_flag_reg = FEL_ADDR_R_PRCM,
        .wdt_base = WDT_SUN8I_BASE,
        .wdt_type = WDT_TYPE_SUN8I,
    },
    {
        .name = "H3/H2+ (sun8i)",
        .id = SOC_ID_H3,
        .fel_flag_reg = FEL_ADDR_R_PRCM,
        .wdt_base = WDT_SUN8I_BASE,
        .wdt_type = WDT_TYPE_SUN8I,
    },
    {
        .name = "H5 (sun50i)",
        .id = SOC_ID_H5,
        .fel_flag_reg = FEL_ADDR_R_PRCM,
        .wdt_base = WDT_SUN8I_BASE,
        .wdt_type = WDT_TYPE_SUN8I,
    },
    {
        .name = "H6 (sun50i)",
        .id = SOC_ID_H6,
        .fel_flag_reg = FEL_ADDR_H6,
        .wdt_base = WDT_H6_BASE,
        .wdt_type = WDT_TYPE_SUN8I,
        .use_kernel_reboot = 0,  /* Try direct watchdog reset first */
    },
    { .name = NULL } /* sentinel */
};

/* Memory barrier macros for ARM */
#if defined(__arm__) || defined(__aarch64__)
#define dsb()  __asm__ __volatile__ ("dsb" : : : "memory")
#define dmb()  __asm__ __volatile__ ("dmb" : : : "memory")
#else
#define dsb()  __sync_synchronize()
#define dmb()  __sync_synchronize()
#endif

static inline void writel(uint32_t value, volatile void *addr)
{
    dmb();
    *(volatile uint32_t *)addr = value;
    dsb();
}

static inline uint32_t readl(volatile void *addr)
{
    uint32_t value;
    value = *(volatile uint32_t *)addr;
    dmb();
    return value;
}

static void *map_physical(int fd, off_t phys_addr, size_t size, off_t *offset_out)
{
    long page_size = sysconf(_SC_PAGESIZE);
    if (page_size < 0)
        page_size = 4096;

    off_t page_addr = phys_addr & ~(page_size - 1);
    *offset_out = phys_addr - page_addr;

    void *map = mmap(NULL, size + *offset_out, PROT_READ | PROT_WRITE,
                     MAP_SHARED, fd, page_addr);
    return map;
}

static uint16_t read_soc_id_at(int fd, uint32_t sram_base_addr)
{
    void *sram_base;
    off_t offset;
    uint32_t ver_reg, soc_id;

    sram_base = map_physical(fd, sram_base_addr, 0x100, &offset);
    if (sram_base == MAP_FAILED)
        return 0;

    volatile uint32_t *ver_ptr = (volatile uint32_t *)((char *)sram_base + offset + SUNXI_SRAM_VER_REG);

    /* Save original value */
    ver_reg = readl(ver_ptr);

    /* Set bit 15 to enable SoC version readout */
    writel(ver_reg | 0x8000, ver_ptr);

    /* Read SoC ID from upper 16 bits */
    soc_id = readl(ver_ptr) >> 16;

    /* Restore original value */
    writel(ver_reg, ver_ptr);

    munmap(sram_base, 0x100 + offset);

    return (uint16_t)soc_id;
}

static const struct soc_info *find_soc(uint16_t soc_id)
{
    const struct soc_info *soc;

    for (soc = soc_table; soc->name; soc++) {
        if (soc->id == soc_id)
            return soc;
    }
    return NULL;
}

static uint16_t dt_soc_id(void)
{
    static const char *paths[] = {
        "/sys/firmware/devicetree/base/compatible",
        "/proc/device-tree/compatible",
        NULL
    };
    char buf[2048];
    const char *path;
    int fd;
    ssize_t n;

    for (int i = 0; paths[i]; i++) {
        path = paths[i];
        fd = open(path, O_RDONLY);
        if (fd < 0)
            continue;
        n = read(fd, buf, sizeof(buf) - 1);
        close(fd);
        if (n <= 0)
            continue;
        buf[n] = '\0';

        for (char *p = buf; p < buf + n; p += strlen(p) + 1) {
            if (!*p)
                break;
            if (strstr(p, "sun50iw6") || strstr(p, "sun50i-h6"))
                return SOC_ID_H6;
            if (strstr(p, "sun50iw2") || strstr(p, "sun50i-h5"))
                return SOC_ID_H5;
            if (strstr(p, "sun8iw7") || strstr(p, "sun8i-h3") || strstr(p, "sun8i-h2"))
                return SOC_ID_H3;
            if (strstr(p, "sun8iw5") || strstr(p, "sun8i-a33") || strstr(p, "sun8i-r16"))
                return SOC_ID_A33;
            if (strstr(p, "sun7i"))
                return SOC_ID_A20;
        }
    }

    fd = open("/proc/cpuinfo", O_RDONLY);
    if (fd >= 0) {
        n = read(fd, buf, sizeof(buf) - 1);
        close(fd);
        if (n > 0) {
            buf[n] = '\0';
            if (strstr(buf, "sun50iw6") || strstr(buf, "sun50i-h6"))
                return SOC_ID_H6;
            if (strstr(buf, "sun50iw2") || strstr(buf, "sun50i-h5"))
                return SOC_ID_H5;
            if (strstr(buf, "sun8iw7") || strstr(buf, "sun8i-h3"))
                return SOC_ID_H3;
            if (strstr(buf, "sun8iw5") || strstr(buf, "sun8i-a33"))
                return SOC_ID_A33;
            if (strstr(buf, "sun7i"))
                return SOC_ID_A20;
        }
    }
    return 0;
}

static int ensure_devmem(void)
{
    const char *path = "/tmp/.devmem.ko";
    int fd;
    size_t off = 0;
    int rc;

    if (access("/dev/mem", R_OK | W_OK) == 0)
        return 1;

    fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (fd < 0) {
        perror("Failed to create temporary devmem.ko");
        return 0;
    }
    while (off < devmem_ko_len) {
        ssize_t n = write(fd, devmem_ko + off, devmem_ko_len - off);
        if (n <= 0) {
            perror("Failed to write embedded devmem.ko");
            close(fd);
            unlink(path);
            return 0;
        }
        off += (size_t)n;
    }
    close(fd);

    rc = system("/sbin/insmod /tmp/.devmem.ko >/dev/null 2>&1");
    unlink(path);
    if (rc != 0) {
        fprintf(stderr, "Failed to insmod embedded devmem.ko (status %d)\n", rc);
        return 0;
    }
    if (access("/dev/mem", R_OK | W_OK) != 0) {
        fprintf(stderr, "Embedded devmem.ko loaded but /dev/mem is still unavailable\n");
        return 0;
    }
    printf("Loaded embedded devmem.ko for H6\n");
    return 1;
}

static const struct soc_info *detect_soc(int fd)
{
    const struct soc_info *soc;
    uint16_t dt_id, old_id, new_id;

    /* Prefer the device tree so H6 never pokes the legacy SRAM address. */
    dt_id = dt_soc_id();
    if (dt_id) {
        soc = find_soc(dt_id);
        if (soc) {
            printf("Detected SoC ID from device tree: 0x%04X\n", dt_id);
            return soc;
        }
    }

    old_id = read_soc_id_at(fd, SUNXI_SRAM_BASE_OLD);
    soc = find_soc(old_id);
    if (soc) {
        printf("Detected SoC ID: 0x%04X\n", old_id);
        return soc;
    }

    printf("No known SoC ID at 0x%08X (read 0x%04X), trying 0x%08X...\n",
           SUNXI_SRAM_BASE_OLD + SUNXI_SRAM_VER_REG, old_id,
           SUNXI_SRAM_BASE_NEW + SUNXI_SRAM_VER_REG);
    new_id = read_soc_id_at(fd, SUNXI_SRAM_BASE_NEW);
    soc = find_soc(new_id);
    if (soc) {
        printf("Detected SoC ID: 0x%04X\n", new_id);
        return soc;
    }

    fprintf(stderr, "Unsupported SoC IDs: old=0x%04X new=0x%04X\n", old_id, new_id);
    fprintf(stderr, "Supported SoCs:");
    for (soc = soc_table; soc->name; soc++)
        fprintf(stderr, " %s (0x%04X)", soc->name, soc->id);
    fprintf(stderr, "\n");
    return NULL;
}

static int trigger_watchdog_reset(int fd, const struct soc_info *soc)
{
    const size_t map_size = 0x20;
    void *wdt_base;
    off_t offset;
    char *base;
    uint32_t val;

    wdt_base = map_physical(fd, soc->wdt_base, map_size, &offset);
    if (wdt_base == MAP_FAILED) {
        fprintf(stderr, "Failed to map watchdog registers: %s\n", strerror(errno));
        return 0;
    }
    base = (char *)wdt_base + offset;

    printf("Triggering watchdog reset...\n");

    switch (soc->wdt_type) {
    case WDT_TYPE_A20:
        /* sun4i-style: cfg/mode share +0x04, ctrl at +0x00 */
        val = readl(base + 0x04);
        val &= ~0x02;
        val |= 0x02;
        writel(val, base + 0x04);
        val = readl(base + 0x04);
        val &= ~(WDT_TIMEOUT_MASK << 3);
        val |= WDT_MODE_EN;
        writel(val, base + 0x04);
        writel(WDT_CTRL_RELOAD, base + 0x00);
        break;
    case WDT_TYPE_SUN8I:
        /* sun6i-style: ctrl +0x10, cfg +0x14, mode +0x18 */
        val = readl(base + 0x14);
        val &= ~0x03;
        val |= 0x01;
        writel(val, base + 0x14);
        val = readl(base + 0x18);
        val &= ~(WDT_TIMEOUT_MASK << 4);
        val |= WDT_MODE_EN;
        writel(val, base + 0x18);
        writel(WDT_CTRL_RELOAD, base + 0x10);
        break;
    }

    munmap(wdt_base, map_size + offset);
    return 1;
}

int main(int argc, char *argv[])
{
    int do_reboot = 0;
    int check_only = 0;
    int fd;
    const struct soc_info *soc;
    void *fel_base;
    off_t offset;
    volatile uint32_t *fel_reg;
    uint32_t readback, initial;

    /* Parse arguments */
    for (int i = 1; i < argc; i++) {
        if (strcmp(argv[i], "-r") == 0 || strcmp(argv[i], "--reboot") == 0) {
            do_reboot = 1;
        } else if (strcmp(argv[i], "-c") == 0 || strcmp(argv[i], "--check") == 0) {
            check_only = 1;
        } else if (strcmp(argv[i], "-h") == 0 || strcmp(argv[i], "--help") == 0) {
            printf("Usage: %s [-r|--reboot] [-c|--check]\n", argv[0]);
            printf("  -r, --reboot  Trigger watchdog reset after writing FEL magic\n");
            printf("  -c, --check   Load embedded devmem.ko if needed and detect SoC only\n");
            printf("\nWrites the FEL magic value to the appropriate register and\n");
            printf("optionally triggers a watchdog reset to enter FEL mode.\n");
            printf("\nSupported SoCs:\n");
            for (const struct soc_info *s = soc_table; s->name; s++)
                printf("  %-20s (0x%04X)  FEL flag at 0x%08X\n",
                       s->name, s->id, s->fel_flag_reg);
            return 0;
        } else {
            fprintf(stderr, "Unknown option: %s\n", argv[i]);
            return 1;
        }
    }

    if (dt_soc_id() == SOC_ID_H6)
        ensure_devmem();

    /* Open /dev/mem */
    fd = open("/dev/mem", O_RDWR | O_SYNC);
    if (fd < 0) {
        perror("Failed to open /dev/mem (are you root?)");
        return 1;
    }

    /* Detect SoC */
    soc = detect_soc(fd);
    if (!soc) {
        close(fd);
        return 1;
    }

    printf("SoC: %s\n", soc->name);
    printf("FEL flag register: 0x%08X\n", soc->fel_flag_reg);

    if (check_only) {
        printf("Check only; not writing FEL flag or resetting.\n");
        close(fd);
        return 0;
    }

    /* Map FEL flag register */
    fel_base = map_physical(fd, soc->fel_flag_reg, 0x10, &offset);
    if (fel_base == MAP_FAILED) {
        fprintf(stderr, "Failed to map FEL flag register: %s\n", strerror(errno));
        close(fd);
        return 1;
    }

    fel_reg = (volatile uint32_t *)((char *)fel_base + offset);

    /* Read initial value */
    initial = readl(fel_reg);
    printf("Initial value: 0x%08X\n", initial);

    /* Write the magic value */
    printf("Writing FEL magic 0x%08X...\n", FEL_MAGIC);
    writel(FEL_MAGIC, fel_reg);

    /* Small delay */
    usleep(1000);

    /* Read back and verify */
    readback = readl(fel_reg);
    printf("Read back:     0x%08X\n", readback);

    if (readback == FEL_MAGIC) {
        printf("Success! FEL magic value written correctly.\n");
    } else {
        fprintf(stderr, "Read back value 0x%08X does not match FEL magic 0x%08X; aborting reset.\n",
                readback, FEL_MAGIC);
        munmap(fel_base, 0x10 + offset);
        close(fd);
        return 1;
    }

    munmap(fel_base, 0x10 + offset);

    /* Trigger reset if requested */
    if (do_reboot) {
        printf("\nSync filesystems...\n");
        sync();
        sync();

        if (soc->use_kernel_reboot) {
            printf("Rebooting via kernel (PSCI)...\n");
            reboot(RB_AUTOBOOT);
            perror("reboot() failed; trying watchdog fallback");
        }

        if (trigger_watchdog_reset(fd, soc)) {
            /* Wait for reset - should not return */
            printf("Waiting for watchdog reset...\n");
            sleep(5);
            fprintf(stderr, "Watchdog reset failed; falling back to kernel reboot\n");
        }

        printf("Rebooting via kernel fallback...\n");
        reboot(RB_AUTOBOOT);
        perror("reboot() failed");

        close(fd);
        return 1;
    } else {
        printf("\nReboot skipped. Run with -r to reboot into FEL mode.\n");
    }

    close(fd);
    return 0;
}
