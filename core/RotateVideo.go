// Package rotate 提供视频旋转功能。
//
// 本文件不引用 archive 包的任何符号,可以整份复制到其它项目直接使用。
// 唯一的外部依赖是 github.com/zhangyiming748/stand(用于带进度条地执行命令),
// 若目标项目没有该依赖,把 runFFmpeg 里的 stand.ExecCommandWithBar 换成
// cmd.Stdout = os.Stdout; cmd.Stderr = os.Stderr; cmd.Run() 即可。
package core

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/zhangyiming748/finder"
	"github.com/zhangyiming748/stand"
)

// 可用的旋转方向
const (
	ToRight = "ClockWise90"  // 顺时针旋转 90 度
	ToLeft  = "ClockWise270" // 逆时针旋转 90 度
)

// 硬件编码器名称,NVENC / QSV / AMF 三者取第一个可用的,都不可用时回退 libx264
const (
	encoderNVENC = "h264_nvenc"
	encoderQSV   = "h264_qsv"
	encoderAMF   = "h264_amf"
)

// opusStereoDownmix libopus 只支持有限的声道布局(如 5.1(side) 等非标布局会报 Invalid channel layout),
// 通过 pan 滤镜显式降级为立体声,表达式中不存在的声道自动按 0 处理,不影响原有的立体声/单声道输入
const opusStereoDownmix = "pan=stereo|c0=FL+0.5*FC+0.5*BL+0.5*SL|c1=FR+0.5*FC+0.5*BR+0.5*SR"

// ffmpegEncoders 缓存 ffmpeg -encoders 的输出,避免每个编码器判断都重新启动一次进程
var (
	ffmpegEncodersOnce sync.Once
	ffmpegEncoders     string
)

// newFFmpegCommand 构造 ffmpeg 命令;HideWindow 保证在无控制台的 GUI 程序里
// 启动 ffmpeg 时不会弹出一个空的黑色终端窗口
func newFFmpegCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("ffmpeg", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

// RotateVideos 处理文件夹中的全部视频。
func RotateVideos(src string, direction string) {
	RotateVideosWithStop(src, direction, nil)
}

// RotateVideosWithStop 在开始处理下一个视频前检查 shouldStop。
// 终止请求不会中断正在执行的 ffmpeg,当前视频完成转换和文件替换后才会停止。
// 返回值表示是否因终止请求跳过了尚未处理的视频。
func RotateVideosWithStop(src string, direction string, shouldStop func() bool) bool {
	videos := finder.FindAllVideos(src)
	log.Printf("共找到 %d 个视频\n", len(videos))
	stopped := false
	for i, video := range videos {
		if shouldStop != nil && shouldStop() {
			log.Printf("收到终止请求,跳过剩余 %d 个视频\n", len(videos)-i)
			stopped = true
			break
		}
		log.Printf("开始旋转第 %d/%d 个视频:%s\n", i+1, len(videos), video)
		rotateVideo(video, direction)
	}
	if !stopped {
		log.Printf("全部处理完成\n")
	}
	return stopped
}

// RotateVideo 把视频顺时针或逆时针旋转 90 度后替换原文件。
// direction 取 ToRight 或 ToLeft;视频优先使用可用的硬件编码器,全部不可用时回退 libx264。
func rotateVideo(src string, direction string) {
	var args []string
	tmp_name := strings.Replace(src, filepath.Ext(src), "_rotate.mp4", 1)
	args = append(args, "-i", src)
	switch direction {
	case ToRight:
		args = append(args, "-vf", "transpose=1")
	case ToLeft:
		args = append(args, "-vf", "transpose=2")
	default:
		log.Printf("请输入正确的旋转方向:%s\n", direction)
		return
	}
	if hasEncoder(encoderNVENC) {
		// NVIDIA NVENC: 使用高质量预设,CRF模式保持画质
		args = append(args, "-c:v", "h264_nvenc")
		args = append(args, "-preset", "p5") // slow预设,质量与速度平衡
		args = append(args, "-rc", "vbr")    // 可变比特率
		args = append(args, "-cq", "18")     // 恒定质量等级,18为高质量
		args = append(args, "-b:v", "0")     // 不限制最大比特率
	} else if hasEncoder(encoderQSV) {
		// Intel QSV: 使用ICQ模式获得最佳质量
		args = append(args, "-c:v", "h264_qsv")
		args = append(args, "-global_quality", "18")   // ICQ质量等级,18为高质量
		args = append(args, "-look_ahead", "1")        // 启用前瞻分析
		args = append(args, "-look_ahead_depth", "40") // 前瞻深度
	} else if hasEncoder(encoderAMF) {
		// AMD AMF: 使用质量优先预设
		args = append(args, "-c:v", "h264_amf")
		args = append(args, "-quality", "quality") // 质量优先模式
		args = append(args, "-qp_i", "18")         // I帧量化参数
		args = append(args, "-qp_p", "20")         // P帧量化参数
		args = append(args, "-qp_b", "22")         // B帧量化参数
	} else {
		// CPU软件编码 libx264: 使用slow预设和CRF 18
		args = append(args, "-c:v", "libx264")
		args = append(args, "-preset", "slow")     // slow预设,质量与压缩率平衡
		args = append(args, "-crf", "18")          // CRF 18,视觉无损级别
		args = append(args, "-pix_fmt", "yuv420p") // 标准像素格式
	}
	args = append(args, "-tag:v", "avc1")
	args = append(args, "-c:a", "libopus")
	args = append(args, "-b:a", "160k")
	args = append(args, "-application", "audio")
	args = append(args, "-af", opusStereoDownmix)
	args = append(args, "-map_chapters", "-1")
	args = append(args, tmp_name)
	cmd := newFFmpegCommand(args...)
	log.Printf("开始执行命令:%s\n", cmd.String())
	if err := stand.ExecCommandWithBar(cmd, src); err != nil {
		log.Printf("旋转失败:%v\n", err)
		return
	}
	// 检查转换后的文件是否为0字节,如果是则说明FFmpeg实际执行失败
	checkOutputFileValid(tmp_name)
	/*
		1. 删除旧文件
		2. 临时文件改为旧文件的文件名
	*/
	if err := os.Remove(src); err != nil {
		log.Printf("删除源文件失败:%v\n", err)
	} else {
		if err := os.Rename(tmp_name, strings.Replace(src, filepath.Ext(src), ".mp4", 1)); err != nil {
			log.Printf("重命名文件失败:%v\n", err)
		}
	}
}

// hasEncoder 判断当前 FFmpeg 构建是否包含指定编码器
func hasEncoder(name string) bool {
	ffmpegEncodersOnce.Do(func() {
		output, err := newFFmpegCommand("-encoders").CombinedOutput()
		if err != nil {
			log.Printf("读取 ffmpeg 编码器列表失败:%v\n", err)
			return
		}
		ffmpegEncoders = string(output)
	})
	return strings.Contains(ffmpegEncoders, name)
}

// checkOutputFileValid 检查输出文件是否有效(非0字节)
// 如果文件大小为0,说明FFmpeg实际执行失败但未返回错误码
func checkOutputFileValid(dst string) {
	dstInfo, err := os.Stat(dst)
	if err != nil {
		log.Fatalf("无法获取目标文件信息:%v\n", err)
	}
	if dstInfo.Size() == 0 {
		log.Printf("错误:转换后的文件大小为0字节,说明FFmpeg执行失败但未返回错误码\n")
		log.Printf("目标文件: %s\n", dst)
		panic(fmt.Sprintf("FFmpeg转换失败:输出文件 %s 大小为0字节", dst))
	}
}
