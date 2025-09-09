package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ISP信息结构
type ISP struct {
	Name    string
	URL     string
	CIDRs   []*net.IPNet
	Records int
}

// 全局ISP列表
var isps = []*ISP{
	{Name: "中国电信IP", URL: "https://ispip.clang.cn/chinatelecom.txt"},
	{Name: "中国联通IP", URL: "https://ispip.clang.cn/unicom_cnc.txt"},
	{Name: "中国移动IP", URL: "https://ispip.clang.cn/cmcc.txt"},
	{Name: "中国广电IP", URL: "https://ispip.clang.cn/chinabtn.txt"},
	{Name: "中国教育网", URL: "https://ispip.clang.cn/cernet.txt"},
	{Name: "电信通/长城宽带/鹏博士", URL: "https://ispip.clang.cn/gwbn.txt"},
	{Name: "中国其他ISP", URL: "https://ispip.clang.cn/othernet.txt"},
}

// 命令行参数
var (
	filePath string
	outPath  string
	debug    bool
)

func init() {
	// 解析命令行参数
	flag.StringVar(&filePath, "file", "", "要处理的IP文件位置")
	flag.StringVar(&outPath, "o", "", "要输出的文件位置")
	flag.BoolVar(&debug, "debug", false, "即时打印在处理什么")
	flag.Parse()

	// 验证必要参数
	if filePath == "" {
		fmt.Println("错误: 必须使用 -file 参数指定要处理的IP文件")
		flag.Usage()
		os.Exit(1)
	}

	// 设置默认输出路径
	if outPath == "" {
		timestamp := time.Now().Format("20060102150405")
		outPath = fmt.Sprintf("output/iplist_%s.txt", timestamp)
	}
}

func main() {
	// 确保数据目录存在
	if err := os.MkdirAll("data", 0755); err != nil {
		fmt.Printf("创建数据目录失败: %v\n", err)
		os.Exit(1)
	}

	// 确保输出目录存在
	outputDir := filepath.Dir(outPath)
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		fmt.Printf("创建输出目录失败: %v\n", err)
		os.Exit(1)
	}

	// 下载或更新CIDR文件
	if err := updateCIDRFiles(); err != nil {
		fmt.Printf("更新CIDR文件时出错: %v\n", err)
		// 不退出，继续使用已有文件
	}

	// 加载CIDR数据
	if err := loadCIDRData(); err != nil {
		fmt.Printf("加载CIDR数据失败: %v\n", err)
		os.Exit(1)
	}

	// 处理IP文件
	results, unmatched, totalProcessed, err := processIPFile(filePath)
	if err != nil {
		fmt.Printf("处理IP文件失败: %v\n", err)
		os.Exit(1)
	}

	// 打印统计信息
	printStatistics(results, unmatched, totalProcessed)

	// 即使只有未匹配的IP，也生成输出文件
	if len(results) == 0 && len(unmatched) == 0 {
		fmt.Println("没有找到任何IP记录，不生成输出文件")
		printSignature()
		return
	}

	// 写入结果到文件
	if err := writeResults(results, unmatched, outPath); err != nil {
		fmt.Printf("写入结果文件失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("处理完成，结果已保存到: %s\n", outPath)
	printSignature()
}

// 打印统计信息
func printStatistics(results map[string][]string, unmatched []string, total int) {
	fmt.Println("\n===== 匹配统计 =====")
	for _, isp := range isps {
		count := len(results[isp.Name])
		if count > 0 {
			fmt.Printf("%s: %d 个\n", isp.Name, count)
		}
	}
	fmt.Printf("未匹配到中国运营商: %d 个\n", len(unmatched))
	fmt.Printf("总处理IP数: %d 个\n", total)
	fmt.Println("===================\n")
}

// 打印签名信息
func printSignature() {
	fmt.Println(`

___________________________________

 如有建议或 BUG 反馈, 欢迎联络作者
 作 者: ED
 联 络: https://t.me/hongkongisp
 服务器推荐: 顺安云 https://www.say.cc`)
}

// 更新CIDR文件，如果文件不存在或已超过7天
func updateCIDRFiles() error {
	for _, isp := range isps {
		filename := filepath.Base(isp.URL)
		path := filepath.Join("data", filename)

		// 检查文件是否存在
		fileInfo, err := os.Stat(path)
		fileExists := err == nil

		// 判断是否需要下载
		needsDownload := false
		if !fileExists {
			needsDownload = true
		} else {
			// 检查文件是否超过7天
			age := time.Since(fileInfo.ModTime())
			if age > 7*24*time.Hour {
				needsDownload = true
			}
		}

		if needsDownload {
			if debug {
				fmt.Printf("正在下载 %s 的CIDR文件...\n", isp.Name)
			}
			if err := downloadFile(isp.URL, path); err != nil {
				fileAge := time.Since(fileInfo.ModTime()).Hours() / 24
				fmt.Printf("警告: 下载 %s 失败: %v，文件已有 %.1f 天未更新，将继续使用旧文件\n",
					isp.Name, err, fileAge)
			} else {
				if debug {
					fmt.Printf("成功下载 %s 的CIDR文件\n", isp.Name)
				}
			}
		} else if debug {
			fmt.Printf("%s 的CIDR文件是最新的，无需更新\n", isp.Name)
		}
	}
	return nil
}

// 下载文件
func downloadFile(url, path string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败，状态码: %d", resp.StatusCode)
	}

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = io.Copy(file, resp.Body)
	return err
}

// 加载CIDR数据到内存
func loadCIDRData() error {
	for _, isp := range isps {
		filename := filepath.Base(isp.URL)
		path := filepath.Join("data", filename)

		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("无法打开 %s 的CIDR文件: %v", isp.Name, err)
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		isp.CIDRs = []*net.IPNet{}
		isp.Records = 0

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}

			_, cidr, err := net.ParseCIDR(line)
			if err != nil {
				if debug {
					fmt.Printf("警告: %s 中的CIDR格式无效: %s\n", isp.Name, line)
				}
				continue
			}

			isp.CIDRs = append(isp.CIDRs, cidr)
			isp.Records++
		}

		if err := scanner.Err(); err != nil {
			return fmt.Errorf("读取 %s 的CIDR文件时出错: %v", isp.Name, err)
		}

		if debug {
			fmt.Printf("已加载 %s 的CIDR数据，共 %d 条记录\n", isp.Name, isp.Records)
		}
	}
	return nil
}

// 处理IP文件，返回查询结果、未匹配的IP和总处理数量
func processIPFile(path string) (map[string][]string, []string, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, err
	}
	defer file.Close()

	results := make(map[string][]string)
	var unmatched []string
	scanner := bufio.NewScanner(file)
	lineNum := 0
	totalProcessed := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if debug {
			fmt.Printf("正在处理第 %d 行: %s\n", lineNum, line)
		}

		// 检查是IP还是CIDR
		var ip net.IP
		var cidr *net.IPNet
		var isCIDR bool

		// 尝试解析为CIDR
		ipAddr, c, err := net.ParseCIDR(line)
		if err == nil {
			cidr = c
			ip = ipAddr
			isCIDR = true
			totalProcessed++
		} else {
			// 尝试解析为IP
			ip = net.ParseIP(line)
			if ip == nil {
				fmt.Printf("警告: 第 %d 行格式无效，不是IP或CIDR: %s，已跳过\n", lineNum, line)
				continue
			}
			isCIDR = false
			totalProcessed++
		}

		// 查找所属ISP
		found := false
		for _, isp := range isps {
			match := false
			
			if isCIDR {
				// 对于CIDR，检查是否完全包含在ISP的某个CIDR中
				for _, ispCIDR := range isp.CIDRs {
					if containsCIDR(ispCIDR, cidr) {
						match = true
						break
					}
				}
			} else {
				// 对于IP，检查是否在ISP的某个CIDR中
				for _, ispCIDR := range isp.CIDRs {
					if ispCIDR.Contains(ip) {
						match = true
						break
					}
				}
			}

			if match {
				results[isp.Name] = append(results[isp.Name], line)
				found = true
				break // 只匹配第一个找到的ISP
			}
		}

		if !found {
			unmatched = append(unmatched, line)
			if debug {
				fmt.Printf("未找到 %s 所属的ISP\n", line)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, 0, err
	}

	return results, unmatched, totalProcessed, nil
}

// 检查一个CIDR是否完全包含另一个CIDR
func containsCIDR(parent, child *net.IPNet) bool {
	// 检查child的IP是否在parent中
	if !parent.Contains(child.IP) {
		return false
	}

	// 检查child的掩码是否比parent的更具体（更长）
	parentMask, _ := parent.Mask.Size()
	childMask, _ := child.Mask.Size()
	
	return childMask >= parentMask
}

// 将结果写入文件，包括未匹配的IP
func writeResults(results map[string][]string, unmatched []string, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	writer := bufio.NewWriter(file)
	defer writer.Flush()

	// 按固定顺序输出ISP结果
	for _, isp := range isps {
		if entries, ok := results[isp.Name]; ok && len(entries) > 0 {
			// 写入ISP名称
			if _, err := writer.WriteString(isp.Name + "\n"); err != nil {
				return err
			}

			// 写入属于该ISP的所有IP/CIDR
			for _, entry := range entries {
				if _, err := writer.WriteString(entry + "\n"); err != nil {
					return err
				}
			}

			// 不同ISP之间空一行
			if _, err := writer.WriteString("\n"); err != nil {
				return err
			}
		}
	}

	// 写入未匹配的IP
	if len(unmatched) > 0 {
		if _, err := writer.WriteString("未匹配到中国运营商\n"); err != nil {
			return err
		}
		for _, entry := range unmatched {
			if _, err := writer.WriteString(entry + "\n"); err != nil {
				return err
			}
		}
	}

	return nil
}
