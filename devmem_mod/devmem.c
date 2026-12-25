/*
 * License / attribution: free to use. If you use this tool, please credit
 * "Entering FEL mode without opening the case" by jj-0:
 * https://github.com/jj-0/fel_mode_from_linux
 * Modifications or improvements should be reported back to jj-0 on GitHub:
 * https://github.com/jj-0
 */
#include <linux/module.h>
#include <linux/kernel.h>
#include <linux/fs.h>
#include <linux/miscdevice.h>
#include <linux/mm.h>
#include <linux/io.h>
#include <linux/uaccess.h>
#include <asm/pgtable.h>

static int devmem_open(struct inode *inode, struct file *file)
{
    return 0;
}

static ssize_t devmem_read(struct file *file, char __user *buf,
                           size_t count, loff_t *ppos)
{
    unsigned long p = (unsigned long)*ppos;
    size_t off;
    void *v;
    size_t n;

    if (*ppos < 0)
        return -EINVAL;
    if (!count)
        return 0;
    if (count > PAGE_SIZE)
        count = PAGE_SIZE;

    off = p & (PAGE_SIZE - 1);
    n = off + count;
    v = ioremap(p & PAGE_MASK, n);
    if (!v)
        return -ENOMEM;

    if (copy_to_user(buf, (char *)v + off, count)) {
        iounmap(v);
        return -EFAULT;
    }
    iounmap(v);
    *ppos += count;
    return count;
}

static ssize_t devmem_write(struct file *file, const char __user *buf,
                            size_t count, loff_t *ppos)
{
    unsigned long p = (unsigned long)*ppos;
    size_t off;
    void *v;
    size_t n;

    if (*ppos < 0)
        return -EINVAL;
    if (!count)
        return 0;
    if (count > PAGE_SIZE)
        count = PAGE_SIZE;

    off = p & (PAGE_SIZE - 1);
    n = off + count;
    v = ioremap(p & PAGE_MASK, n);
    if (!v)
        return -ENOMEM;

    if (copy_from_user((char *)v + off, buf, count)) {
        iounmap(v);
        return -EFAULT;
    }
    iounmap(v);
    *ppos += count;
    return count;
}

static int devmem_mmap(struct file *file, struct vm_area_struct *vma)
{
    unsigned long size = vma->vm_end - vma->vm_start;

    if (!size)
        return -EINVAL;

    vma->vm_page_prot = pgprot_noncached(vma->vm_page_prot);
    if (remap_pfn_range(vma, vma->vm_start, vma->vm_pgoff, size,
                        vma->vm_page_prot))
        return -EAGAIN;
    return 0;
}

static const struct file_operations devmem_fops = {
    .owner = THIS_MODULE,
    .llseek = default_llseek,
    .open = devmem_open,
    .read = devmem_read,
    .write = devmem_write,
    .mmap = devmem_mmap,
};

static struct miscdevice devmem_misc = {
    .minor = MISC_DYNAMIC_MINOR,
    .name = "mem",
    .fops = &devmem_fops,
    .mode = 0666,
};

static int __init devmem_init(void)
{
    int ret = misc_register(&devmem_misc);
    if (ret)
        pr_err("devmem: misc_register failed: %d\n", ret);
    return ret;
}

static void __exit devmem_exit(void)
{
    misc_deregister(&devmem_misc);
}

module_init(devmem_init);
module_exit(devmem_exit);

MODULE_LICENSE("GPL");
MODULE_DESCRIPTION("Minimal /dev/mem physical memory access driver");
